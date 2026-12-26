// SPDX-License-Identifier: AGPL-3.0-only
package autoupdate

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/human-agent65535/modemdeck/internal/btlite"
)

func testKey(seed byte) ed25519.PrivateKey {
	return ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, 32))
}

func public(key ed25519.PrivateKey) ed25519.PublicKey { return key.Public().(ed25519.PublicKey) }

func stickBundle(key ed25519.PrivateKey, board string, epoch uint64, payload []byte) []byte {
	sum := sha256.Sum256(payload)
	manifest, _ := json.Marshal(map[string]any{"format": 2, "kind": "application", "board": board, "epoch": epoch,
		"development_fixtures": false, "files": []any{map[string]any{"name": "a", "bytes": len(payload), "sha256": hex.EncodeToString(sum[:])}}})
	out := binary.BigEndian.AppendUint32([]byte("RSHAPP01"), uint32(len(manifest)))
	out = append(out, manifest...)
	out = append(out, ed25519.Sign(key, append([]byte(stickDomain), manifest...))...)
	return append(out, payload...)
}

type asset struct {
	name string
	data []byte
}

// github serves releases and records which files were requested.
type github struct {
	mu     sync.Mutex
	down   bool
	broken map[string]bool
	hits   map[string]int
	repos  map[string][]githubRelease
	files  map[string][]byte
	server *httptest.Server
}

func newGitHub(t *testing.T) *github {
	g := &github{broken: map[string]bool{}, hits: map[string]int{}, repos: map[string][]githubRelease{}, files: map[string][]byte{}}
	g.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.hits[filepath.Base(r.URL.Path)]++
		if g.down {
			http.Error(w, "down", 503)
			return
		}
		if repo, ok := strings.CutPrefix(r.URL.Path, "/repos/"); ok {
			_ = json.NewEncoder(w).Encode(g.repos[strings.TrimSuffix(repo, "/releases")])
			return
		}
		data, ok := g.files[r.URL.Path]
		if !ok || g.broken[filepath.Base(r.URL.Path)] {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
	}))
	t.Cleanup(g.server.Close)
	return g
}

func (g *github) publish(p product, tag string, preview bool, assets ...asset) {
	g.mu.Lock()
	defer g.mu.Unlock()
	row := map[string]any{"tag_name": tag, "prerelease": preview}
	list := []any{}
	for _, a := range assets {
		sum := sha256.Sum256(a.data)
		list = append(list, map[string]any{"name": a.name, "size": len(a.data), "state": "uploaded", "digest": "sha256:" + hex.EncodeToString(sum[:])})
		g.files["/"+p.repo+"/releases/download/"+tag+"/"+a.name] = a.data
	}
	row["assets"] = list
	raw, _ := json.Marshal(row)
	var release githubRelease
	_ = json.Unmarshal(raw, &release)
	g.repos[p.repo] = append([]githubRelease{release}, g.repos[p.repo]...)
}

type fixture struct {
	manager *Manager
	options Options
	github  *github
	sticks  []Stick
	current string
	native  bool
	dht     string
	bts     []*btlite.Client
}

func version(tag string) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(strings.Split(tag, "-")[0], "v"))
	return n
}

func setup(t *testing.T) *fixture {
	f := &fixture{github: newGitHub(t), current: "v1"}
	f.options = Options{Dir: t.TempDir(), Arch: "arm64", Current: func() string { return f.current }, Native: func() bool { return f.native },
		Sticks: func() []Stick { return f.sticks }, ValidTag: func(tag string) bool { return version(tag) > 0 },
		Newer:    func(a, b string) bool { return version(a) > version(b) },
		HubKey:   func() (ed25519.PublicKey, error) { return public(testKey(1)), nil },
		StickKey: func() (ed25519.PublicKey, error) { return public(testKey(2)), nil }}
	f.open(t)
	return f
}

func (f *fixture) open(t *testing.T) {
	m, err := New(f.options)
	if err != nil {
		t.Fatal(err)
	}
	m.api, m.assets, m.pause = f.github.server.URL, f.github.server.URL, time.Millisecond
	m.http = f.github.server.Client()
	m.bt = func() (*btlite.Client, error) { return f.newBT(t) }
	f.manager = m
	t.Cleanup(func() {
		for _, c := range m.ready {
			c.file.Close()
		}
	})
}

func (f *fixture) newBT(t *testing.T) (*btlite.Client, error) {
	bootstrap := []string{}
	if f.dht != "" {
		bootstrap = append(bootstrap, f.dht)
	}
	c, err := btlite.New(btlite.Options{Local: true, Bootstrap: bootstrap, UploadBytes: 64 << 20})
	if err == nil {
		t.Cleanup(c.Close)
	}
	return c, err
}

func (f *fixture) item(kind string) Item {
	for _, item := range f.manager.Status().Items {
		if item.Kind == kind {
			return item
		}
	}
	return Item{}
}

func hubAssets(tag string) ([]byte, []asset) {
	data := bytes.Repeat([]byte("hub "+tag+" "), 90000)
	return data, []asset{{hubName("arm64"), data}, {hubName("arm64") + ".sig", ed25519.Sign(testKey(1), data)}}
}

func feed(key ed25519.PrivateKey, p product, channel, tag string, files map[string][]byte, sigs map[string][]byte) []byte {
	list := []any{}
	for name, data := range files {
		sum := sha256.Sum256(data)
		info, _ := btlite.Build(name, int64(len(data)), bytes.NewReader(data))
		hash := info.Hash()
		entry := map[string]any{"n": name, "l": int64(len(data)), "s": sum[:], "h": hash[:]}
		if sigs[name] != nil {
			entry["g"] = sigs[name]
		}
		list = append(list, entry)
	}
	preview := int64(0)
	if channel == "beta" {
		preview = 1
	}
	value := btlite.Encode(map[string]any{"t": tag, "p": preview, "f": list})
	salt := p.salt(channel)
	signed := append([]byte("4:salt"), btlite.Encode(salt)...)
	signed = append(signed, "3:seqi7e1:v"...)
	signed = append(signed, value...)
	return btlite.Encode(map[string]any{"k": []byte(public(key)), "salt": salt, "seq": int64(7), "sig": ed25519.Sign(key, signed), "v": value})
}

func TestFleetComparisonIsIndependentOfDownloadEligibility(t *testing.T) {
	f := setup(t)
	f.native, f.current = true, "v4"
	f.sticks = []Stick{{"paired", 220}, {"unknown", 219}, {"removed", 200}}
	f.manager.Learn("removed", "ufi003-v02")
	f.manager.Learn("paired", "ufi001c")
	f.sticks = f.sticks[:2]
	_, hub := hubAssets("v3")
	f.github.publish(hubProduct, "v3", false, hub...)
	f.github.repos[hubProduct.repo][0].Body = " NAS notes "
	bundle := stickBundle(testKey(2), "ufi001c", 218, []byte("app"))
	f.github.publish(stickProduct, "fw-218", false,
		asset{"rustsimhub-ufi001c-218.rshapp", bundle},
		asset{"rustsimhub-ufi001c-210.rshapp", bundle})
	f.github.repos[stickProduct.repo][0].Body = strings.Repeat("更新", 900)
	f.github.publish(stickProduct, "fw-221-beta", true, asset{"rustsimhub-ufi001c-221.rshapp", bundle})
	if err := f.manager.round(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	s := f.manager.Status()
	if len(s.Items) != 0 || len(s.Latest) != 2 || s.Latest[0].Notes != "NAS notes" || s.Latest[1].Epoch != 218 {
		t.Fatalf("wrong public release or suggested downgrade: %+v", s)
	}
	if got := s.Latest[1].Notes; len(got) > 4096 || !utf8.ValidString(got) || !strings.HasSuffix(got, "…") {
		t.Fatal("expected bounded UTF-8 release notes")
	}
	if len(s.Boards) != 1 || s.Boards["paired"] != "ufi001c" {
		t.Fatal("unexpected board disclosure", s.Boards)
	}
	s.Latest[1].Epoch = 42
	delete(s.Boards, "paired")
	if next := f.manager.Status(); next.Latest[1].Epoch != 218 || next.Boards["paired"] == "" {
		t.Fatal("response aliases manager data")
	}
	if err := f.manager.SetSettings(Settings{Channel: "beta"}); err != nil {
		t.Fatal(err)
	}
	if next := f.manager.Status(); len(next.Latest) != 0 || !next.Checked.IsZero() {
		t.Fatal("old channel shown after switching")
	}
}

func TestStickPackagesAreDownloadedOncePerBoardAndNarrowedToUsedBoards(t *testing.T) {
	f := setup(t)
	f.sticks = []Stick{{"a", 200}, {"b", 200}, {"c", 205}, {"d", 210}}
	one, two := stickBundle(testKey(2), "ufi003-v02", 210, []byte("one")), stickBundle(testKey(2), "ufi001c", 210, []byte("two"))
	f.github.publish(stickProduct, "fw-210", false, asset{"rustsimhub-ufi003-v02-210.rshapp", one}, asset{"rustsimhub-ufi001c-210.rshapp", two})
	f.github.publish(stickProduct, "fw-211-preview", true, asset{"rustsimhub-ufi001c-211.rshapp", two})
	if err := f.manager.round(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if item := f.item("ufi003-v02"); item.Phase != "ready" || item.Epoch != 210 || item.Targets != 3 || item.Done != item.Total {
		t.Fatalf("%+v", item)
	}
	if got := f.manager.StickPackages("a"); len(got) != 2 {
		t.Fatal(got)
	}
	f.manager.Learn("a", "ufi001c")
	f.manager.Learn("b", "ufi001c")
	f.manager.Learn("c", "ufi001c")
	if got := f.manager.StickPackages("a"); len(got) != 1 || got[0] != "ufi001c" || f.item("ufi003-v02").Kind != "" || f.item("ufi001c").Targets != 3 {
		t.Fatal(got)
	}
	data, epoch, err := f.manager.StickPackage("ufi001c")
	if err != nil || epoch != 210 || !bytes.Equal(data, two) {
		t.Fatal(epoch, err)
	}
	if err := f.manager.round(t.Context(), false); err != nil || f.github.hits["rustsimhub-ufi001c-210.rshapp"] != 1 {
		t.Fatal("downloaded again", err)
	}
	f.sticks = []Stick{{"a", 210}}
	if len(f.manager.Status().Items) != 0 {
		t.Fatal("nothing left to update")
	}
	// The cache survives a restart, but a changed file does not.
	f.open(t)
	f.manager.restore()
	if len(f.manager.ready) != 2 {
		t.Fatal(f.manager.ready)
	}
	path := f.manager.ready["ufi001c"].path
	changed := append([]byte(nil), two...)
	changed[len(changed)-1] ^= 1
	if err := os.WriteFile(path, changed, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.manager.StickPackage("ufi001c"); err == nil {
		t.Fatal("changed cache was offered")
	}
	f.open(t)
	f.manager.restore()
	if f.manager.ready["ufi001c"] != nil || f.manager.ready["ufi003-v02"] == nil {
		t.Fatal("restore did not check signatures")
	}
}

func TestUnsignedPackagesNeverReachTheCache(t *testing.T) {
	f := setup(t)
	f.sticks = []Stick{{"a", 1}}
	good := stickBundle(testKey(2), "ufi001c", 9, []byte("x"))
	for name, data := range map[string][]byte{
		"key":     stickBundle(testKey(3), "ufi001c", 9, []byte("x")),
		"board":   stickBundle(testKey(2), "ufi003-v02", 9, []byte("x")),
		"epoch":   stickBundle(testKey(2), "ufi001c", 8, []byte("x")),
		"payload": append(good[:len(good)-1:len(good)-1], 'y'),
		"tail":    append(good[:len(good):len(good)], 'y'),
	} {
		f.github.repos = map[string][]githubRelease{}
		f.github.publish(stickProduct, "fw-9", false, asset{"rustsimhub-ufi001c-9.rshapp", data})
		if err := f.manager.round(t.Context(), false); err == nil || f.item("ufi001c").Phase != "error" || len(f.manager.ready) != 0 {
			t.Fatal(name, err)
		}
		if files, _ := filepath.Glob(filepath.Join(f.options.Dir, "ufi001c", "*")); len(files) != 0 {
			t.Fatal(name, files)
		}
	}
}

func TestHubPackageIsReadyForTheRootWorker(t *testing.T) {
	f := setup(t)
	f.native = true
	data, assets := hubAssets("v2")
	f.github.publish(hubProduct, "v2", false, assets...)
	f.github.publish(hubProduct, "v3-rc.1", true, assets...)
	if err := f.manager.round(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if tag, ok := f.manager.HubReady(); !ok || tag != "v2" {
		t.Fatal(tag, ok)
	}
	got, err := os.ReadFile(filepath.Join(f.options.Dir, "hub", "v2", hubName("arm64")))
	sig, _ := os.ReadFile(filepath.Join(f.options.Dir, "hub", "v2", hubName("arm64")+".sig"))
	if err != nil || !bytes.Equal(got, data) || !ed25519.Verify(public(testKey(1)), got, sig) {
		t.Fatal(err)
	}
	f.current = "v2"
	if _, ok := f.manager.HubReady(); ok || len(f.manager.Status().Items) != 0 {
		t.Fatal("installed version offered again")
	}
}

func TestSwitchesAreKeptAndManualModeOnlyReports(t *testing.T) {
	f := setup(t)
	f.sticks = []Stick{{"a", 1}}
	f.github.publish(stickProduct, "fw-9", false, asset{"rustsimhub-ufi001c-9.rshapp", stickBundle(testKey(2), "ufi001c", 9, nil)})
	if err := f.manager.SetSettings(Settings{Channel: "nightly"}); err == nil {
		t.Fatal("unknown channel")
	}
	if err := f.manager.SetSettings(Settings{Channel: "stable"}); err != nil {
		t.Fatal(err)
	}
	_ = f.manager.round(t.Context(), false)
	if item := f.item("ufi001c"); item.Phase != "available" || f.manager.client != nil {
		t.Fatalf("%+v", item)
	}
	_ = f.manager.round(t.Context(), true)
	if item := f.item("ufi001c"); item.Phase != "ready" {
		t.Fatalf("%+v", item)
	}
	f.open(t)
	if f.manager.settings.Auto || f.manager.settings.P2P {
		t.Fatal("settings were lost")
	}
}

// startDHT answers like one ordinary node, for lookups without the internet.
func startDHT(t *testing.T, announced chan<- uint16, stored ...[]byte) string {
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	items, peers := map[string]map[string]any{}, map[string][]any{}
	for _, raw := range stored {
		value, _ := btlite.Decode(raw)
		item := value.(map[string]any)
		target := sha1.Sum([]byte(item["k"].(string) + item["salt"].(string)))
		items[string(target[:])] = map[string]any{"k": item["k"], "sig": item["sig"], "seq": item["seq"], "v": btlite.Raw(item["v"].(string))}
	}
	go func() {
		buffer := make([]byte, 4096)
		for {
			n, from, err := conn.ReadFrom(buffer)
			if err != nil {
				return
			}
			value, err := btlite.Decode(buffer[:n])
			if err != nil {
				continue
			}
			query := value.(map[string]any)
			args := query["a"].(map[string]any)
			body := map[string]any{"id": strings.Repeat("7", 20), "token": "t"}
			switch query["q"] {
			case "get":
				for k, v := range items[args["target"].(string)] {
					body[k] = v
				}
			case "get_peers":
				if list := peers[args["info_hash"].(string)]; list != nil {
					body["values"] = list
				}
			case "announce_peer":
				address := binary.BigEndian.AppendUint16([]byte{127, 0, 0, 1}, uint16(args["port"].(int64)))
				peers[args["info_hash"].(string)] = append(peers[args["info_hash"].(string)], string(address))
				if announced != nil {
					select {
					case announced <- uint16(args["port"].(int64)):
					default:
					}
				}
			}
			_, _ = conn.WriteTo(btlite.Encode(map[string]any{"t": query["t"], "y": "r", "r": body}), from)
		}
	}()
	return conn.LocalAddr().String()
}

func seed(t *testing.T, f *fixture, name string, data []byte) netip.AddrPort {
	c, err := f.newBT(t)
	if err != nil {
		t.Fatal(err)
	}
	info, err := btlite.Build(name, int64(len(data)), bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	c.Seed(info, bytes.NewReader(data))
	return netip.MustParseAddrPort(fmt.Sprintf("127.0.0.1:%d", c.Port()))
}

func TestBitTorrentTakesOverWhenTheDownloadAddressFails(t *testing.T) {
	f := setup(t)
	if err := f.manager.SetSettings(Settings{Auto: true, P2P: true, Channel: "stable"}); err != nil {
		t.Fatal(err)
	}
	f.sticks = []Stick{{"a", 1}}
	name := "rustsimhub-ufi001c-9.rshapp"
	data := stickBundle(testKey(2), "ufi001c", 9, bytes.Repeat([]byte("payload"), 100000))
	f.github.publish(stickProduct, "fw-9", false, asset{name, data},
		asset{stickProduct.feedName(), feed(testKey(2), stickProduct, "stable", "fw-9", map[string][]byte{name: data}, nil)})
	f.github.broken[name] = true
	f.manager.hints = []netip.AddrPort{seed(t, f, name, data)}
	if err := f.manager.round(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if got, _, err := f.manager.StickPackage("ufi001c"); err != nil || !bytes.Equal(got, data) {
		t.Fatal(err)
	}
	if f.github.hits[name] == 0 || f.manager.Status().Sharing != 1 {
		t.Fatal("GitHub should be tried first and the result shared")
	}
}

func TestUpdateWithoutGitHub(t *testing.T) {
	f := setup(t)
	if err := f.manager.SetSettings(Settings{Auto: true, P2P: true, Channel: "stable"}); err != nil {
		t.Fatal(err)
	}
	f.native, f.github.down = true, true
	data, assets := hubAssets("v2")
	name := hubName("arm64")
	good := feed(testKey(1), hubProduct, "stable", "v2", map[string][]byte{name: data}, map[string][]byte{name: assets[1].data})
	// Seed advertises in a goroutine. Wait until the local DHT actually
	// has the peer before attempting the GitHub-free download.
	announced := make(chan uint16, 1)
	f.dht = startDHT(t, announced, good)
	want := seed(t, f, name, data)
	select {
	case port := <-announced:
		if port != want.Port() {
			t.Fatal("unexpected seed")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("seed never reached local DHT")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if err := f.manager.round(ctx, false); err != nil {
		t.Fatal(err)
	}
	if tag, ok := f.manager.HubReady(); !ok || tag != "v2" {
		t.Fatal(tag, ok)
	}
}

func TestForgedFeedIsIgnored(t *testing.T) {
	f := setup(t)
	if err := f.manager.SetSettings(Settings{Auto: true, P2P: true, Channel: "stable"}); err != nil {
		t.Fatal(err)
	}
	f.native, f.github.down = true, true
	data, assets := hubAssets("v2")
	name := hubName("arm64")
	forged := feed(testKey(9), hubProduct, "stable", "v2", map[string][]byte{name: data}, map[string][]byte{name: assets[1].data})
	value, _ := btlite.Decode(forged)
	item := value.(map[string]any)
	item["k"] = string(public(testKey(1)))
	f.dht = startDHT(t, nil, btlite.Encode(item))
	if err := f.manager.round(t.Context(), false); err == nil {
		t.Fatal("no source answered, yet the check passed")
	}
	if len(f.manager.Status().Items) != 0 || len(f.manager.feeds) != 0 {
		t.Fatal("forged feed was used")
	}
}

func TestInterruptedDownloadContinues(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789"), 50000)
	ranges := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ranges = append(ranges, r.Header.Get("Range"))
		if len(ranges) == 1 {
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			_, _ = w.Write(data[:300000])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
	}))
	defer server.Close()
	f := setup(t)
	f.manager.assets = server.URL
	file, _ := os.CreateTemp(t.TempDir(), "")
	defer file.Close()
	r := &release{Tag: "x", Name: "y", Size: int64(len(data))}
	if err := f.manager.overHTTP(t.Context(), hubProduct, r, file, false, func(int64) {}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(file.Name())
	if !bytes.Equal(got, data) || len(ranges) != 2 || !strings.HasPrefix(ranges[1], "bytes=") {
		t.Fatal(ranges, len(got))
	}
	r.Size--
	if err := f.manager.overHTTP(t.Context(), hubProduct, r, file, false, func(int64) {}); !errors.Is(err, errRelease) {
		t.Fatal("oversized answer accepted", err)
	}
}

func TestRedirectsStayOnGitHub(t *testing.T) {
	for address, ok := range map[string]bool{"https://release-assets.githubusercontent.com/x": true, "https://objects.githubusercontent.com/x": true,
		"http://github.com/x": false, "https://example.com/x": false, "https://github.com.example.com/x": false, "https://192.168.1.1/": false} {
		req, _ := http.NewRequest("GET", address, nil)
		if (redirect(req, []*http.Request{req}) == nil) != ok {
			t.Fatal(address)
		}
	}
}

func TestPublishedPackagesVerifyWithTheEmbeddedKey(t *testing.T) {
	path := os.Getenv("RUSTSIMHUB_PUBLISHED_PACKAGE")
	if path == "" {
		t.Skip("set RUSTSIMHUB_PUBLISHED_PACKAGE to a released .rshapp")
	}
	data, err := os.ReadFile(path)
	match := stickName.FindStringSubmatch(filepath.Base(path))
	if err != nil || match == nil {
		t.Fatal(err)
	}
	epoch, _ := strconv.ParseUint(match[2], 10, 63)
	if err := verifyStick(data, StickPublicKey, match[1], epoch); err != nil {
		t.Fatal(err)
	}
}

func TestStableStickDoesNotTrustBetaOrForgedBytes(t *testing.T) {
	f := setup(t)
	data := stickBundle(testKey(2), "ufi003-v02", 9, []byte("app"))
	a := asset{"rustsimhub-ufi003-v02-9.rshapp", data}
	f.github.publish(stickProduct, "app9", true, a)
	f.github.publish(stickProduct, "app-9-rc.1", false, a)
	check := func() ([]byte, uint64, string, error) { return f.manager.StableStick(t.Context(), "ufi003-v02", 8) }
	if pkg, _, _, e := check(); e != nil || pkg != nil {
		t.Fatal("accepted preview", e)
	}
	f.github.publish(stickProduct, "app-9", false, a)
	if pkg, epoch, hash, e := check(); e != nil || epoch != 9 || len(hash) != 64 || !bytes.Equal(pkg, data) {
		t.Fatal("valid release refused", e)
	}
	if pkg, _, _, _ := f.manager.StableStick(t.Context(), "ufi003-v02", 9); pkg != nil {
		t.Fatal("reinstall")
	}
	f.github.publish(stickProduct, "app-10", false, asset{"rustsimhub-ufi003-v02-10.rshapp", stickBundle(testKey(6), "ufi003-v02", 10, []byte("forged"))})
	if pkg, _, _, e := check(); !errors.Is(e, ErrPilotSignature) || pkg != nil {
		t.Fatal("wrong signing key accepted")
	}
}

func TestManualInstallKeepsPreviewOutOfStableCache(t *testing.T) {
	f := setup(t)
	f.current = "v1-rc.8"
	f.native = true
	f.sticks = []Stick{{"paired", 213}}
	f.open(t)
	m := f.manager
	if m.Status().Settings.Channel != "stable" || !m.Status().Settings.Auto {
		t.Fatal("test installation opted into beta or disabled download")
	}
	data := stickBundle(testKey(2), "ufi003-v02", 217, []byte("signed candidate"))
	f.github.publish(stickProduct, "app-217", true, asset{"rustsimhub-ufi003-v02-217.rshapp", data})
	if m.SetSettings(Settings{Auto: true, Channel: "beta"}) != nil || m.round(t.Context(), false) != nil || len(m.StickPackages("paired")) != 1 {
		t.Fatal("explicit beta missing")
	}
	if m.SetSettings(Settings{Auto: true, Channel: "stable"}) != nil {
		t.Fatal("settings")
	}
	check := func(m *Manager) {
		if len(m.StickPackages("paired")) != 0 || len(m.Status().Items) != 0 {
			t.Fatal("stale preview")
		}
		if _, _, err := m.StickPackage("ufi003-v02"); err == nil {
			t.Fatal("beta bytes exposed")
		}
	}
	check(m)
	f.open(t)
	f.manager.restore()
	check(f.manager)
}

func TestManualInstallDownloadRequestIsNotLost(t *testing.T) {
	f := setup(t)
	f.open(t)
	m := f.manager
	m.Check(false)
	m.Check(true)
	m.Check(false)
	if len(m.trigger) != 1 || !m.manualDownload {
		t.Fatal("a status check overrode the manual download")
	}
	if err := m.SetSettings(Settings{Auto: false, Channel: "beta"}); err != nil || m.manualDownload {
		t.Fatal("a manual download crossed channels", err)
	}
}
