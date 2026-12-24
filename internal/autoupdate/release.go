// SPDX-License-Identifier: AGPL-3.0-only

// Package autoupdate downloads signed releases ahead of time, so that an
// administrator only has to press one button. It fetches from the built-in
// GitHub address or from other installations over BitTorrent, and keeps a file
// only after its Ed25519 release signature has been checked. It never installs.
package autoupdate

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/human-agent65535/modemdeck/internal/btlite"
)

const (
	Hub         = "hub"
	maxHub      = 96 << 20
	maxStick    = 24<<20 + 8192 + 76
	stickDomain = "RustSimHub.AppManifest.v1\x00"
)

// Boards are the stick models a package can be published for.
var Boards = []string{"ufi003-v02", "ufi001c"}

var (
	errRelease   = errors.New("release is not usable")
	errSignature = errors.New("release signature check failed")
	releaseTag   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,95}$`)
	previewTag   = regexp.MustCompile(`(?i)(^|[._+-])(preview|alpha|beta|nightly|rc|dev)([0-9._+-]|$)`)
	stickName    = regexp.MustCompile(`^rustsimhub-(ufi003-v02|ufi001c)-([1-9][0-9]{0,14})\.rshapp$`)
	digestText   = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

type product struct {
	name string // DHT salt prefix and feed file name
	repo string
}

var (
	hubProduct   = product{"nassimhub", "Viper-Boss/NasSimHub"}
	stickProduct = product{"rustsimhub", "Viper-Boss/RustSimHub"}
)

func (p product) feedName() string { return p.name + "-update.feed" }
func (p product) salt(channel string) string {
	return p.name + "/" + channel
}

// release describes one package. Everything in it is a hint until verify passes.
type release struct {
	Kind    string
	Tag     string
	Preview bool
	Epoch   uint64
	Name    string
	Size    int64
	SHA256  []byte
	Sig     []byte
	Torrent *btlite.Hash
	Asset   bool   // published on GitHub under the standard address
	Notes   string `json:"-"` // untrusted display text only; never cached or shared
}

type githubRelease struct {
	Tag     string `json:"tag_name"`
	Body    string `json:"body"`
	Draft   bool   `json:"draft"`
	Preview bool   `json:"prerelease"`
	Assets  []struct {
		Name   string `json:"name"`
		Size   int64  `json:"size"`
		State  string `json:"state"`
		Digest string `json:"digest"`
	} `json:"assets"`
}

func hubName(arch string) string { return "nassimhub-linux-" + arch + ".tgz" }

// Bound polling responses even for releases with very long Markdown bodies.
func releaseNotes(body string) string {
	body = strings.TrimSpace(body)
	if len(body) <= 4096 {
		return body
	}
	end := 4096 - len("…")
	for !utf8.RuneStart(body[end]) {
		end--
	}
	return body[:end] + "…"
}

func (m *Manager) fromGitHub(p product, rows []githubRelease) (out []release, feeds map[string]bool) {
	feeds = map[string]bool{}
	for _, row := range rows {
		if row.Draft || !releaseTag.MatchString(row.Tag) {
			continue
		}
		names := map[string]bool{}
		for _, a := range row.Assets {
			names[a.Name] = a.State == "" || a.State == "uploaded"
		}
		feeds[row.Tag] = names[p.feedName()]
		notes := releaseNotes(row.Body)
		for _, a := range row.Assets {
			r := release{Tag: row.Tag, Preview: row.Preview || previewTag.MatchString(row.Tag), Name: a.Name, Size: a.Size, Asset: true}
			if !names[a.Name] {
				continue
			}
			if digestText.MatchString(a.Digest) {
				r.SHA256, _ = hex.DecodeString(a.Digest[7:])
			}
			if p == hubProduct {
				if a.Name != hubName(m.options.Arch) || !names[a.Name+".sig"] {
					continue
				}
				r.Kind = Hub
			}
			if m.acceptable(p, &r) {
				r.Notes = notes
				out = append(out, r)
			}
		}
	}
	return out, feeds
}

// acceptable applies the same shape rules to GitHub and DHT descriptions.
func (m *Manager) acceptable(p product, r *release) bool {
	if !releaseTag.MatchString(r.Tag) || r.SHA256 != nil && len(r.SHA256) != 32 {
		return false
	}
	if p == hubProduct {
		return r.Kind == Hub && r.Name == hubName(m.options.Arch) && r.Size > 0 && r.Size <= maxHub &&
			m.options.ValidTag(r.Tag) && r.Preview == strings.Contains(r.Tag, "-")
	}
	match := stickName.FindStringSubmatch(r.Name)
	if match == nil || r.Size < 76 || r.Size > maxStick {
		return false
	}
	epoch, err := strconv.ParseUint(match[2], 10, 63)
	r.Kind, r.Epoch = match[1], epoch
	return err == nil
}

// fromFeed reads the signed description carried by the DHT.
func (m *Manager) fromFeed(p product, item *btlite.Item, channel string) (out []release) {
	value, err := btlite.Decode(item.Value)
	if err != nil {
		return nil
	}
	root, _ := value.(map[string]any)
	tag, _ := root["t"].(string)
	preview, ok := root["p"].(int64)
	if !ok || (preview != 0 && preview != 1) {
		return nil
	}
	files, _ := root["f"].([]any)
	if (preview != 0) != (channel == "beta") || (channel == "stable" && previewTag.MatchString(tag)) {
		return nil
	}
	for _, entry := range files {
		file, _ := entry.(map[string]any)
		text := func(key string) string { v, _ := file[key].(string); return v }
		size, _ := file["l"].(int64)
		if len(text("h")) != 20 || len(text("s")) != 32 {
			continue
		}
		hash := btlite.Hash([]byte(text("h")))
		r := release{Tag: tag, Preview: preview != 0 || previewTag.MatchString(tag), Name: text("n"), Size: size, SHA256: []byte(text("s")), Torrent: &hash}
		if p == hubProduct {
			if r.Name != hubName(m.options.Arch) || len(text("g")) != ed25519.SignatureSize {
				continue
			}
			r.Kind, r.Sig = Hub, []byte(text("g"))
		}
		if m.acceptable(p, &r) {
			out = append(out, r)
		}
	}
	return out
}

func (m *Manager) newer(a, b *release) bool {
	if a.Kind == Hub {
		return m.options.Newer(a.Tag, b.Tag)
	}
	return a.Epoch > b.Epoch
}

// verify is the only gate between downloaded bytes and the update cache.
func (m *Manager) verify(r *release, data []byte) error {
	if int64(len(data)) != r.Size {
		return errRelease
	}
	if r.SHA256 != nil {
		if sum := sha256.Sum256(data); string(sum[:]) != string(r.SHA256) {
			return errRelease
		}
	}
	if r.Kind == Hub {
		key, err := m.options.HubKey()
		if err != nil {
			return err
		}
		if len(r.Sig) != ed25519.SignatureSize || !ed25519.Verify(key, data, r.Sig) {
			return errSignature
		}
		return nil
	}
	key, err := m.options.StickKey()
	if err != nil {
		return err
	}
	return verifyStick(data, key, r.Kind, r.Epoch)
}

// verifyStick checks an RSHAPP01 package the way the stick does. The stick
// repeats every check with its own key and remains the final authority.
func verifyStick(data []byte, key ed25519.PublicKey, board string, epoch uint64) error {
	if len(data) < 76 || len(data) > maxStick || string(data[:8]) != "RSHAPP01" {
		return errRelease
	}
	size := int(binary.BigEndian.Uint32(data[8:12]))
	if size == 0 || size > 8192 || len(data) < 12+size+64 {
		return errRelease
	}
	raw, rest := data[12:12+size], data[12+size:]
	if !ed25519.Verify(key, append([]byte(stickDomain), raw...), rest[:64]) {
		return errSignature
	}
	rest = rest[64:]
	var manifest struct {
		Kind, Board string
		Epoch       uint64
		Fixtures    bool `json:"development_fixtures"`
		Files       []struct {
			Bytes  int64
			SHA256 string
		}
	}
	if json.Unmarshal(raw, &manifest) != nil || manifest.Kind != "application" || manifest.Fixtures || manifest.Board != board || manifest.Epoch != epoch {
		return errRelease
	}
	for _, file := range manifest.Files {
		if file.Bytes < 0 || file.Bytes > int64(len(rest)) {
			return errRelease
		}
		sum := sha256.Sum256(rest[:file.Bytes])
		if hex.EncodeToString(sum[:]) != file.SHA256 {
			return errRelease
		}
		rest = rest[file.Bytes:]
	}
	if len(rest) != 0 {
		return errRelease
	}
	return nil
}
