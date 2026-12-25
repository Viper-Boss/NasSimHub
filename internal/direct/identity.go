// SPDX-License-Identifier: AGPL-3.0-only

// Package direct connects paired NAS to each other without a server.
//
// Two NAS are paired once with a code. After that each publishes its current
// addresses, encrypted for the other one, in the public BitTorrent DHT, both
// open their routers at the same moment, and the first path that answers
// carries a QUIC connection on which both ends prove their paired identity.
//
// When no direct path exists, the same messages, encrypted for the peer, go
// through NKN or through another paired NAS that both sides are connected to.
package direct

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/human-agent65535/modemdeck/internal/btlite"
)

const (
	protocolLabel = "nassimhub-direct-1"
	serverName    = "nassimhub-direct"
	codeBytes     = 10 // 80 random bits: pairing records can be guessed at offline
	maxNameBytes  = 60
	maxNKNAddress = 120
	maxCertSize   = 450
)

var (
	ErrInvalidCode = errors.New("配对码不正确，应为 16 位字母和数字")
	errSealed      = errors.New("not readable with this pairing")

	codeEncoding = base32.NewEncoding("ABCDEFGHJKLMNPQRSTUVWXYZ23456789").WithPadding(base32.NoPadding)
)

// identity is this NAS for all of its peers.
type identity struct {
	certificate tls.Certificate
	exchange    *ecdh.PrivateKey
	id          string
}

// storedIdentity keeps the certificate itself: peers pin its exact bytes, which
// another Go version might encode differently from the same key.
type storedIdentity struct {
	Seed        []byte `json:"seed"`
	Exchange    []byte `json:"exchange"`
	Certificate []byte `json:"certificate"`
}

func newIdentity() ([]byte, error) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	exchange, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(public)
	template := &x509.Certificate{
		SerialNumber: new(big.Int).SetBytes(digest[:8]),
		Subject:      pkix.Name{CommonName: serverName},
		DNSNames:     []string{serverName},
		// Identity is the pinned certificate, not its age, and a NAS that has
		// lost its clock must not lose its peers as well.
		NotBefore:             time.Date(1990, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:              time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
	}
	certificate, err := x509.CreateCertificate(rand.Reader, template, template, public, private)
	if err != nil {
		return nil, err
	}
	return json.Marshal(storedIdentity{private.Seed(), exchange.Bytes(), certificate})
}

func parseIdentity(encoded []byte) (*identity, error) {
	var stored storedIdentity
	if err := json.Unmarshal(encoded, &stored); err != nil {
		return nil, err
	}
	if len(stored.Seed) != ed25519.SeedSize {
		return nil, errors.New("direct identity is damaged")
	}
	exchange, err := ecdh.X25519().NewPrivateKey(stored.Exchange)
	if err != nil {
		return nil, err
	}
	private := ed25519.NewKeyFromSeed(stored.Seed)
	leaf, err := x509.ParseCertificate(stored.Certificate)
	if err != nil {
		return nil, err
	}
	if !private.Public().(ed25519.PublicKey).Equal(leaf.PublicKey) {
		return nil, errors.New("direct identity does not match its certificate")
	}
	return &identity{
		certificate: tls.Certificate{Certificate: [][]byte{stored.Certificate}, PrivateKey: private, Leaf: leaf},
		exchange:    exchange,
		id:          peerID(stored.Certificate, exchange.PublicKey().Bytes()),
	}, nil
}

func (i *identity) certificateBytes() []byte { return i.certificate.Certificate[0] }

func peerID(certificate, exchange []byte) string {
	digest := sha256.New()
	digest.Write([]byte(protocolLabel))
	digest.Write(certificate)
	digest.Write(exchange)
	return hex.EncodeToString(digest.Sum(nil)[:16])
}

// contact is what one NAS tells another while pairing.
type contact struct {
	Certificate []byte `json:"c"`
	Exchange    []byte `json:"x"`
	Name        string `json:"n"`
	NKN         string `json:"k,omitempty"`
	// Seen names the identity this side has read, so that each side stores
	// the pairing only once it knows that the other one has read it as well.
	Seen string `json:"s,omitempty"`
}

func (c contact) id() string { return peerID(c.Certificate, c.Exchange) }

func (c contact) validate() error {
	if len(c.Certificate) > maxCertSize || len(c.Name) > maxNameBytes || len(c.NKN) > maxNKNAddress || !utf8.ValidString(c.Name) {
		return errSealed
	}
	leaf, err := x509.ParseCertificate(c.Certificate)
	if err != nil {
		return err
	}
	if _, ok := leaf.PublicKey.(ed25519.PublicKey); !ok || leaf.VerifyHostname(serverName) != nil {
		return errSealed
	}
	_, err = ecdh.X25519().NewPublicKey(c.Exchange)
	return err
}

// cleanName fits a name into a pairing record.
func cleanName(name string) string {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f || r == utf8.RuneError {
			return -1
		}
		return r
	}, name))
	for len(name) > maxNameBytes {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	return name
}

// checkCode is short enough to compare by eye and the same on both sides.
func checkCode(a, b string) string {
	if a > b {
		a, b = b, a
	}
	digest := sha256.Sum256([]byte(protocolLabel + " check " + a + b))
	return fmt.Sprintf("%06d", binary.BigEndian.Uint64(digest[:8])%1_000_000)
}

func newCode() (string, []byte) {
	secret := make([]byte, codeBytes)
	_, _ = rand.Read(secret)
	text := codeEncoding.EncodeToString(secret)
	return text[:4] + "-" + text[4:8] + "-" + text[8:12] + "-" + text[12:], secret
}

func parseCode(code string) ([]byte, error) {
	secret, err := codeEncoding.DecodeString(strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(code)))
	if err != nil || len(secret) != codeBytes {
		return nil, ErrInvalidCode
	}
	return secret, nil
}

// channel is what two sides sharing a secret can seal for each other.
type channel struct {
	secret     []byte
	own, other string
	send, recv cipher.AEAD
}

func derive(secret []byte, label string, size int) []byte {
	key, err := hkdf.Key(sha256.New, secret, nil, protocolLabel+" "+label, size)
	if err != nil {
		panic(err) // Only an oversized length can fail.
	}
	return key
}

func newChannel(secret []byte, own, other string) channel {
	seal := func(side string) cipher.AEAD {
		block, err := aes.NewCipher(derive(secret, "seal "+side, 32))
		if err != nil {
			panic(err)
		}
		aead, err := cipher.NewGCM(block)
		if err != nil {
			panic(err)
		}
		return aead
	}
	return channel{secret: secret, own: own, other: other, send: seal(own), recv: seal(other)}
}

// channelTo depends on both identities, so only these two NAS can derive it.
func (i *identity) channelTo(id string, exchange []byte) (channel, error) {
	public, err := ecdh.X25519().NewPublicKey(exchange)
	if err != nil {
		return channel{}, err
	}
	shared, err := i.exchange.ECDH(public)
	if err != nil {
		return channel{}, err
	}
	first, second := i.id, id
	if first > second {
		first, second = second, first
	}
	return newChannel(derive(shared, "pair "+first+" "+second, 32), i.id, id), nil
}

func (c channel) seal(plain []byte, label string) []byte {
	nonce := make([]byte, 12)
	_, _ = rand.Read(nonce)
	return c.send.Seal(nonce, nonce, plain, []byte(label))
}

func (c channel) open(sealed []byte, label string) ([]byte, error) {
	if len(sealed) < 12 {
		return nil, errSealed
	}
	plain, err := c.recv.Open(nil, sealed[:12], sealed[12:], []byte(label))
	if err != nil {
		return nil, errSealed
	}
	return plain, nil
}

// place is where one side publishes during period. The key and the salt both
// change with the period, so nodes storing the records can neither follow a
// NAS from day to day nor tell this program's records from others.
func (c channel) place(side string, period int64) (ed25519.PrivateKey, string) {
	label := fmt.Sprintf("%s %d", side, period)
	return ed25519.NewKeyFromSeed(derive(c.secret, "place "+label, 32)), hex.EncodeToString(derive(c.secret, "salt "+label, 8))
}

func (c channel) item(value any, period, sequence int64) (*btlite.Item, error) {
	plain, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	key, salt := c.place(c.own, period)
	return btlite.SignItem(key, salt, sequence, btlite.Encode(c.seal(plain, "record"))), nil
}

func (c channel) read(item *btlite.Item, value any) error {
	decoded, err := btlite.Decode(item.Value)
	if err != nil {
		return err
	}
	text, ok := decoded.(string)
	if !ok {
		return errSealed
	}
	plain, err := c.open([]byte(text), "record")
	if err != nil {
		return err
	}
	return json.Unmarshal(plain, value)
}

// period is the day whose place is in use.
func period(at time.Time) int64 { return at.Unix() / 86400 }

// periods are the days worth using at a time: near midnight the other side may
// already, or still, be in another one.
func periods(at time.Time) []int64 {
	out := []int64{period(at)}
	for _, near := range []time.Time{at.Add(-time.Hour), at.Add(time.Hour)} {
		if period(near) != out[0] {
			out = append(out, period(near))
		}
	}
	return out
}
