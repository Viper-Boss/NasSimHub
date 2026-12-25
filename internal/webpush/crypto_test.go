package webpush

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"
)

// The worked example in RFC 8291, section 5 and appendix A.
func TestEncryptMatchesRFC8291Example(t *testing.T) {
	t.Parallel()
	private, err := decodeKey("yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw")
	if err != nil {
		t.Fatal(err)
	}
	ephemeral, err := ecdh.P256().NewPrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	salt, err := decodeKey("DGv6ra1nlYgDCS1FRnbzlw")
	if err != nil {
		t.Fatal(err)
	}
	body, err := encryptWith(
		[]byte("When I grow up, I want to be a watermelon"), 0,
		"BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4",
		"BTBZMqHH6r4Tts7J_aSIgg", ephemeral, salt,
	)
	if err != nil {
		t.Fatal(err)
	}
	const want = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIg" +
		"Dll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if got := encoding.EncodeToString(body); got != want {
		t.Fatalf("body = %s", got)
	}
}

// browser is the receiving end of a subscription.
type browser struct {
	key    *ecdh.PrivateKey
	secret []byte
}

func newBrowser(t *testing.T) browser {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	secret := make([]byte, 16)
	_, _ = rand.Read(secret)
	return browser{key: key, secret: secret}
}

func (b browser) p256dh() string { return encoding.EncodeToString(b.key.PublicKey().Bytes()) }
func (b browser) auth() string   { return encoding.EncodeToString(b.secret) }

func (b browser) decrypt(body []byte) ([]byte, error) {
	if len(body) < 86 || binary.BigEndian.Uint32(body[16:20]) != recordSize || body[20] != 65 {
		return nil, errors.New("malformed header")
	}
	salt, sender := body[:16], body[21:86]
	public, err := ecdh.P256().NewPublicKey(sender)
	if err != nil {
		return nil, err
	}
	shared, err := b.key.ECDH(public)
	if err != nil {
		return nil, err
	}
	info := "WebPush: info\x00" + string(b.key.PublicKey().Bytes()) + string(sender)
	input, _ := hkdf.Key(sha256.New, shared, b.secret, info, 32)
	key, _ := hkdf.Key(sha256.New, input, salt, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Key(sha256.New, input, salt, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(key)
	aead, _ := cipher.NewGCM(block)
	record, err := aead.Open(nil, nonce, body[86:], nil)
	if err != nil {
		return nil, err
	}
	record = bytes.TrimRight(record, "\x00")
	return bytes.TrimSuffix(record, []byte{2}), nil
}

func TestEncryptedLengthDoesNotFollowTheText(t *testing.T) {
	t.Parallel()
	receiver := newBrowser(t)
	var lengths []int
	for _, text := range []string{"1", strings.Repeat("验证码", 30)} {
		body, err := encrypt([]byte(text), receiver.p256dh(), receiver.auth())
		if err != nil {
			t.Fatal(err)
		}
		if got, err := receiver.decrypt(body); err != nil || string(got) != text {
			t.Fatalf("decrypted %q, %v", got, err)
		}
		lengths = append(lengths, len(body))
	}
	if lengths[0] != lengths[1] {
		t.Fatalf("lengths = %v", lengths)
	}
	for _, size := range []int{maximumPlaintext - 1, maximumPlaintext} {
		body, err := encrypt(bytes.Repeat([]byte("a"), size), receiver.p256dh(), receiver.auth())
		if err != nil || len(body) > recordSize {
			t.Fatalf("%d byte text gave %d bytes, %v", size, len(body), err)
		}
	}
	if _, err := encrypt(make([]byte, maximumPlaintext+1), receiver.p256dh(), receiver.auth()); err == nil {
		t.Fatal("oversized text was accepted")
	}
}

func TestAuthorizationIsAVerifiableVAPIDToken(t *testing.T) {
	t.Parallel()
	key, encoded, err := newIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if again, err := parseIdentity(encoded); err != nil || again.public != key.public {
		t.Fatalf("stored identity = %v, %v", again.public, err)
	}
	expires := time.Unix(1_800_000_000, 0)
	header, err := key.authorization("https://push.example", contact, expires)
	if err != nil {
		t.Fatal(err)
	}
	token, public, ok := strings.Cut(strings.TrimPrefix(header, "vapid t="), ", k=")
	parts := strings.Split(token, ".")
	if !ok || public != key.public || len(parts) != 3 {
		t.Fatalf("header = %q", header)
	}
	signature, _ := decodeKey(parts[2])
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if len(signature) != 64 || !ecdsa.Verify(&key.private.PublicKey, digest[:],
		new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:])) {
		t.Fatal("signature does not verify")
	}
	raw, _ := decodeKey(parts[1])
	var claims map[string]any
	if err := json.Unmarshal(raw, &claims); err != nil || claims["aud"] != "https://push.example" ||
		claims["exp"] != float64(expires.Unix()) || claims["sub"] != contact {
		t.Fatalf("claims = %v, %v", claims, err)
	}
}

func TestOnlyKnownPushServicesAreContacted(t *testing.T) {
	t.Parallel()
	for _, value := range []string{
		"https://fcm.googleapis.com/fcm/send/a:b",
		"https://updates.push.services.mozilla.com/wpush/v2/a",
		"https://wns2-par02p.notify.windows.com/w/?token=a",
		"https://web.push.apple.com/a",
	} {
		if _, err := validateEndpoint(value); err != nil {
			t.Errorf("%s refused: %v", value, err)
		}
	}
	for _, value := range []string{
		"", "http://fcm.googleapis.com/a", "https://192.168.1.1/a", "https://127.0.0.1/a",
		"https://[::1]/a", "https://localhost/a", "https://router.lan/a",
		"https://fcm.googleapis.com:8443/a", "https://user@fcm.googleapis.com/a",
		"https://fcm.googleapis.com.evil.example/a", "https://evilpush.services.mozilla.com/a",
		"https://push.apple.com.evil.example/a", "https://evil.example/fcm.googleapis.com",
		"https://fcm.googleapis.com@192.168.1.1/a", "//fcm.googleapis.com/a",
		"https://fcm.googleapis.com/a#b", "https://FCM.googleapis.com/a",
		"https://fcm.googleapis.com/" + strings.Repeat("a", maximumEndpointLength),
	} {
		if _, err := validateEndpoint(value); err == nil {
			t.Errorf("%.80s accepted", value)
		}
	}
}

func TestParseProxyNeverEchoesTheValue(t *testing.T) {
	t.Parallel()
	if proxy, err := ParseProxy(" "); err != nil || proxy != nil {
		t.Fatalf("empty proxy = %v, %v", proxy, err)
	}
	if proxy, err := ParseProxy("socks5h://192.0.2.10:1080"); err != nil || proxy.Host != "192.0.2.10:1080" {
		t.Fatalf("proxy = %v, %v", proxy, err)
	}
	for _, value := range []string{"ftp://user:hunter2@192.0.2.10", "hunter2", "http://%zz:hunter2@x"} {
		if _, err := ParseProxy(value); err == nil || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("ParseProxy error = %v", err)
		}
	}
}
