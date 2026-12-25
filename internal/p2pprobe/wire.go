// SPDX-License-Identifier: AGPL-3.0-only

// Package p2pprobe measures whether two machines behind different routers can
// find each other through the public BitTorrent DHT and then exchange UDP
// directly. It is a measuring tool: it reads no gateway data and keeps nothing.
package p2pprobe

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"

	"github.com/human-agent65535/modemdeck/internal/btlite"
)

const (
	codeBytes = 10 // 80 random bits: the records can be fetched and guessed at offline
	itemSalt  = "nassimhub-p2p-probe-1"
	// Not a digit, i, l or d, so no datagram can be taken for a DHT message.
	magic         = "\xffNP1"
	packetSize    = len(magic) + 12 + 9 + 16
	maxCandidates = 6
)

const (
	kindPing byte = 1
	kindPong byte = 2
)

var codeEncoding = base32.NewEncoding("ABCDEFGHJKLMNPQRSTUVWXYZ23456789").WithPadding(base32.NoPadding)

// NewCode returns a one-time code for both machines.
func NewCode() string {
	var raw [codeBytes]byte
	_, _ = rand.Read(raw[:])
	text := codeEncoding.EncodeToString(raw[:])
	return text[:4] + "-" + text[4:8] + "-" + text[8:12] + "-" + text[12:]
}

func parseCode(code string) ([]byte, error) {
	code = strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(code))
	secret, err := codeEncoding.DecodeString(code)
	if err != nil || len(secret) != codeBytes {
		return nil, errors.New("测试码不正确，应为 16 位字母和数字")
	}
	return secret, nil
}

// keys are one side's view: what it signs and sends, what it expects back.
type keys struct {
	sign       ed25519.PrivateKey
	peer       [32]byte
	send, recv cipher.AEAD
}

func deriveKeys(secret []byte, creator bool) keys {
	derive := func(name string) []byte {
		key, err := hkdf.Key(sha256.New, secret, nil, itemSalt+" "+name, 32)
		if err != nil {
			panic(err) // Only an oversized length can fail.
		}
		return key
	}
	seal := func(side string) cipher.AEAD {
		block, err := aes.NewCipher(derive("seal " + side))
		if err != nil {
			panic(err)
		}
		aead, err := cipher.NewGCM(block)
		if err != nil {
			panic(err)
		}
		return aead
	}
	own, other := "creator", "guest"
	if !creator {
		own, other = other, own
	}
	return keys{
		sign: ed25519.NewKeyFromSeed(derive("sign " + own)),
		peer: [32]byte(ed25519.NewKeyFromSeed(derive("sign " + other)).Public().(ed25519.PublicKey)),
		send: seal(own), recv: seal(other),
	}
}

func seal(aead cipher.AEAD, plain []byte, label string) []byte {
	nonce := make([]byte, 12)
	_, _ = rand.Read(nonce)
	return aead.Seal(nonce, nonce, plain, []byte(label))
}

func open(aead cipher.AEAD, sealed []byte, label string) ([]byte, error) {
	if len(sealed) < 12 {
		return nil, errors.New("too short")
	}
	return aead.Open(nil, sealed[:12], sealed[12:], []byte(label))
}

// record is what one side publishes. Only the holder of the code can read it.
type record struct {
	Issued     int64            `json:"t"`
	NAT        NAT              `json:"n"`
	Candidates []netip.AddrPort `json:"c"`
}

func (k keys) item(r record, seq int64) (*btlite.Item, error) {
	plain, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	return btlite.SignItem(k.sign, itemSalt, seq, btlite.Encode(seal(k.send, plain, "record"))), nil
}

func (k keys) record(item *btlite.Item) (record, error) {
	var r record
	value, err := btlite.Decode(item.Value)
	if err != nil {
		return r, err
	}
	text, ok := value.(string)
	if !ok {
		return r, errors.New("not a record")
	}
	plain, err := open(k.recv, []byte(text), "record")
	if err != nil {
		return r, err
	}
	err = json.Unmarshal(plain, &r)
	if len(r.Candidates) > maxCandidates {
		r.Candidates = r.Candidates[:maxCandidates]
	}
	return r, err
}

func (k keys) packet(kind byte, sequence uint64) []byte {
	plain := binary.BigEndian.AppendUint64([]byte{kind}, sequence)
	return append([]byte(magic), seal(k.send, plain, "packet")...)
}

func (k keys) parse(packet []byte) (kind byte, sequence uint64, ok bool) {
	if len(packet) != packetSize || string(packet[:len(magic)]) != magic {
		return 0, 0, false
	}
	plain, err := open(k.recv, packet[len(magic):], "packet")
	if err != nil || len(plain) != 9 {
		return 0, 0, false
	}
	return plain[0], binary.BigEndian.Uint64(plain[1:]), true
}
