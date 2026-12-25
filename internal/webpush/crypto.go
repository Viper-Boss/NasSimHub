// Package webpush delivers notifications to browsers that are not open, using
// the W3C Push API: RFC 8030 for delivery, RFC 8291 for payload encryption and
// RFC 8292 (VAPID) to identify this gateway. The push service run by the
// browser's vendor sees when a notification is sent and to which browser, but
// not what it says.
package webpush

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
)

const (
	recordSize = 4096
	// header (86) + tag (16) + delimiter (1) must fit in one record together
	// with the text, and every push service accepts a 4096 byte body.
	maximumPlaintext = recordSize - 86 - 16 - 1
	// Messages are padded to a multiple of this, so their length does not
	// tell the push service how long the text is.
	paddingBlock = 512
)

var encoding = base64.RawURLEncoding

func decodeKey(value string) ([]byte, error) {
	return encoding.DecodeString(strings.TrimRight(strings.TrimSpace(value), "="))
}

// encrypt produces an aes128gcm body for one browser.
func encrypt(plaintext []byte, p256dh, authSecret string) ([]byte, error) {
	ephemeral, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate message key: %w", err)
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("generate message salt: %w", err)
	}
	padding := (paddingBlock - (len(plaintext)+1)%paddingBlock) % paddingBlock
	if len(plaintext)+padding > maximumPlaintext {
		padding = max(0, maximumPlaintext-len(plaintext))
	}
	return encryptWith(plaintext, padding, p256dh, authSecret, ephemeral, salt)
}

func encryptWith(
	plaintext []byte,
	padding int,
	p256dh, authSecret string,
	ephemeral *ecdh.PrivateKey,
	salt []byte,
) ([]byte, error) {
	if len(plaintext) > maximumPlaintext || padding < 0 || padding > maximumPlaintext-len(plaintext) {
		return nil, errors.New("notification is too long")
	}
	receiver, secret, err := subscriptionKeys(p256dh, authSecret)
	if err != nil {
		return nil, err
	}
	shared, err := ephemeral.ECDH(receiver)
	if err != nil {
		return nil, fmt.Errorf("agree message key: %w", err)
	}
	sender := ephemeral.PublicKey().Bytes()
	info := "WebPush: info\x00" + string(receiver.Bytes()) + string(sender)
	inputKey, err := hkdf.Key(sha256.New, shared, secret, info, 32)
	if err != nil {
		return nil, err
	}
	contentKey, err := hkdf.Key(sha256.New, inputKey, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, inputKey, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(contentKey)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	record := make([]byte, 0, maximumPlaintext+1)
	record = append(record, plaintext...)
	record = append(record, 2) // the last record
	record = append(record, make([]byte, padding)...)

	body := make([]byte, 0, recordSize)
	body = append(body, salt...)
	body = binary.BigEndian.AppendUint32(body, recordSize)
	body = append(body, byte(len(sender)))
	body = append(body, sender...)
	return aead.Seal(body, nonce, record, nil), nil
}

func subscriptionKeys(p256dh, authSecret string) (*ecdh.PublicKey, []byte, error) {
	point, err := decodeKey(p256dh)
	if err != nil {
		return nil, nil, ErrInvalidSubscription
	}
	receiver, err := ecdh.P256().NewPublicKey(point)
	if err != nil {
		return nil, nil, ErrInvalidSubscription
	}
	secret, err := decodeKey(authSecret)
	if err != nil || len(secret) != 16 {
		return nil, nil, ErrInvalidSubscription
	}
	return receiver, secret, nil
}

type identity struct {
	private *ecdsa.PrivateKey
	public  string
}

func newIdentity() (identity, []byte, error) {
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return identity{}, nil, fmt.Errorf("generate Web Push identity: %w", err)
	}
	encoded, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		return identity{}, nil, fmt.Errorf("encode Web Push identity: %w", err)
	}
	result, err := identityFor(private)
	return result, encoded, err
}

func parseIdentity(encoded []byte) (identity, error) {
	parsed, err := x509.ParsePKCS8PrivateKey(encoded)
	if err != nil {
		return identity{}, fmt.Errorf("decode Web Push identity: %w", err)
	}
	private, ok := parsed.(*ecdsa.PrivateKey)
	if !ok || private.Curve != elliptic.P256() {
		return identity{}, errors.New("Web Push identity is not a P-256 key")
	}
	return identityFor(private)
}

func identityFor(private *ecdsa.PrivateKey) (identity, error) {
	public, err := private.PublicKey.ECDH()
	if err != nil {
		return identity{}, fmt.Errorf("encode Web Push public key: %w", err)
	}
	return identity{private: private, public: encoding.EncodeToString(public.Bytes())}, nil
}

// authorization signs a VAPID token for one push service origin.
func (key identity) authorization(audience, contact string, expires time.Time) (string, error) {
	claims, err := json.Marshal(struct {
		Audience string `json:"aud"`
		Expires  int64  `json:"exp"`
		Subject  string `json:"sub"`
	}{audience, expires.Unix(), contact})
	if err != nil {
		return "", err
	}
	signed := encoding.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) +
		"." + encoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(signed))
	r, s, err := ecdsa.Sign(rand.Reader, key.private, digest[:])
	if err != nil {
		return "", fmt.Errorf("sign Web Push token: %w", err)
	}
	return "vapid t=" + signed + "." + encoding.EncodeToString(rawSignature(r, s)) +
		", k=" + key.public, nil
}

func rawSignature(r, s *big.Int) []byte {
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	return signature
}
