// SPDX-License-Identifier: AGPL-3.0-only
package autoupdate

import (
	"bytes"
	"context"
	"crypto/ed25519"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/human-agent65535/modemdeck/internal/btlite"
)

// StickPublicKey is the release key published with RustSimHub releases. It lets
// the gateway reject a bad package before offering it to any stick.
//
//go:embed rustsimhub-release.public
var StickPublicKey []byte

const (
	checkEvery = 6 * time.Hour
	retryAfter = 30 * time.Minute
	feedEvery  = time.Hour
	btPort     = 47577
	uploadRate = 1 << 20
)

type Settings struct {
	InstallHub bool   `json:"install_hub"`
	Auto       bool   `json:"auto"`
	P2P        bool   `json:"p2p"`
	Channel    string `json:"channel"`
}

func (s Settings) valid() bool {
	return (s.Channel == "stable" || s.Channel == "beta") && (!s.InstallHub || s.Auto && s.Channel == "stable")
}

// Stick is a paired device. Version zero means that it has not reported yet.
type Stick struct {
	ID      string
	Version uint64
}

type Options struct {
	Dir      string
	Arch     string
	Current  func() string // installed native version
	Native   func() bool   // this installation can use native packages
	Sticks   func() []Stick
	ValidTag func(string) bool
	Newer    func(tag, than string) bool
	HubKey   func() (ed25519.PublicKey, error)
	StickKey func() (ed25519.PublicKey, error)
}

// Item is the state of one package kind as shown to the administrator.
type Item struct {
	Kind  string `json:"kind"`
	Phase string `json:"phase"` // idle, available, downloading, verifying, ready, error
	Tag   string `json:"tag,omitempty"`
	Epoch uint64 `json:"epoch,omitempty"`
	Done  int64  `json:"done"`
	Total int64  `json:"total"`
	Via   string `json:"via,omitempty"` // github, bt
	Error string `json:"error,omitempty"`
	// Targets counts paired sticks that may still need this package.
	Targets int `json:"targets,omitempty"`
}

// Published is for comparison, never proof that a package is installable.
// Unlike Items, it includes versions at or below the locally installed one.
type Published struct {
	Kind  string `json:"kind"`
	Tag   string `json:"tag"`
	Epoch uint64 `json:"epoch,omitempty"`
	Notes string `json:"notes,omitempty"`
}

type Status struct {
	Settings Settings          `json:"settings"`
	Checking bool              `json:"checking"`
	Checked  time.Time         `json:"checked"`
	Failed   bool              `json:"failed"`
	Items    []Item            `json:"items"`
	Peers    int               `json:"peers"`
	Uploaded int64             `json:"uploaded"`
	Sharing  int               `json:"sharing"`
	Latest   []Published       `json:"latest"`
	Boards   map[string]string `json:"boards"`
}

type cached struct {
	release release
	path    string
	file    *os.File
	hash    btlite.Hash
}

type Manager struct {
	options        Options
	http           *http.Client
	api            string
	assets         string
	pause          time.Duration
	hints          []netip.AddrPort
	bt             func() (*btlite.Client, error)
	trigger        chan struct{}
	manualDownload bool

	mu       sync.Mutex
	settings Settings
	boards   map[string]string
	latest   []Published
	items    map[string]*Item
	ready    map[string]*cached
	feeds    map[string]*btlite.Item
	client   *btlite.Client
	checking bool
	failed   bool
	checked  time.Time
	stop     context.CancelFunc
}

func New(options Options) (*Manager, error) {
	if err := os.MkdirAll(options.Dir, 0o700); err != nil {
		return nil, err
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 25 * time.Second
	transport.DisableCompression = true
	m := &Manager{options: options, http: &http.Client{Transport: transport, CheckRedirect: redirect}, api: apiHost, assets: assetHost,
		pause: 5 * time.Second, trigger: make(chan struct{}, 1), boards: map[string]string{}, items: map[string]*Item{},
		ready: map[string]*cached{}, feeds: map[string]*btlite.Item{},
		bt: func() (*btlite.Client, error) {
			return btlite.New(btlite.Options{Port: btPort, UploadBytes: uploadRate})
		}}
	m.settings = Settings{Auto: true, Channel: "stable"}
	var saved struct {
		Settings *Settings         `json:"settings"`
		Boards   map[string]string `json:"boards"`
	}
	if data, err := os.ReadFile(m.path("settings.json")); err == nil && json.Unmarshal(data, &saved) == nil {
		if saved.Settings != nil && saved.Settings.valid() {
			m.settings = *saved.Settings
		}
		for id, board := range saved.Boards {
			m.boards[id] = board
		}
	}
	return m, nil
}

func (m *Manager) path(parts ...string) string {
	return filepath.Join(append([]string{m.options.Dir}, parts...)...)
}

func writeFile(path string, data []byte) error {
	next := path + ".tmp"
	if err := os.WriteFile(next, data, 0o600); err != nil {
		return err
	}
	return os.Rename(next, path)
}

// save must be called with the lock held.
func (m *Manager) save() error {
	data, err := json.Marshal(map[string]any{"settings": m.settings, "boards": m.boards})
	if err != nil {
		return err
	}
	return writeFile(m.path("settings.json"), data)
}

func (m *Manager) SetSettings(next Settings) error {
	if !next.valid() {
		return errRelease
	}
	m.mu.Lock()
	before := m.settings
	m.settings = next
	if err := m.save(); err != nil {
		m.settings = before
		m.mu.Unlock()
		return err
	}
	if before.Channel != next.Channel {
		// Don't present a queued beta as stable while the next check is pending.
		clear(m.items)
		m.latest, m.checked, m.failed = nil, time.Time{}, false
		for kind, c := range m.ready {
			if c.release.Preview && next.Channel != "beta" {
				if m.client != nil {
					m.client.Remove(c.hash)
				}
				c.file.Close()
				delete(m.ready, kind)
				continue
			}
			m.show(kind, "ready", &c.release)
		}
	}
	if before != next {
		m.manualDownload = false
		for kind, item := range m.items {
			if item.Phase == "downloading" || item.Phase == "verifying" {
				delete(m.items, kind)
			}
		}
	}
	if m.stop != nil && before != next {
		m.stop() // the running check used the old settings
	}
	if !next.P2P && m.client != nil {
		m.client.Close()
		m.client = nil
	}
	m.mu.Unlock()
	m.Check(false)
	return nil
}

// Learn remembers which package a stick accepted, so that later rounds fetch
// only the boards that are really in use.
func (m *Manager) Learn(id, board string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.boards[id] == board {
		return
	}
	known := map[string]bool{}
	for _, stick := range m.options.Sticks() {
		known[stick.ID] = true
	}
	for old := range m.boards {
		if !known[old] {
			delete(m.boards, old)
		}
	}
	m.boards[id] = board
	_ = m.save()
}

// Check asks the background worker for a new round without waiting for it.
func (m *Manager) Check(download bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.manualDownload = m.manualDownload || download
	select {
	case m.trigger <- struct{}{}:
	default:
	}
}

func (m *Manager) targets(kind string, epoch uint64) (count int) {
	for _, stick := range m.options.Sticks() {
		if board := m.boards[stick.ID]; stick.Version < epoch && (board == "" || board == kind) {
			count++
		}
	}
	return count
}

func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := Status{Settings: m.settings, Checking: m.checking, Checked: m.checked, Failed: m.failed, Items: []Item{}}
	s.Latest = append([]Published{}, m.latest...)
	s.Boards = make(map[string]string)
	// Never expose a saved board binding for a device no longer paired.
	for _, stick := range m.options.Sticks() {
		if board := m.boards[stick.ID]; board != "" {
			s.Boards[stick.ID] = board
		}
	}
	for _, kind := range append([]string{Hub}, Boards...) {
		item := m.items[kind]
		if item == nil {
			continue
		}
		view := *item
		if kind == Hub {
			if !m.options.Native() || view.Tag != "" && !m.options.Newer(view.Tag, m.options.Current()) {
				continue
			}
		} else if view.Targets = m.targets(kind, view.Epoch); view.Targets == 0 {
			continue
		}
		s.Items = append(s.Items, view)
	}
	if m.client != nil {
		s.Peers, s.Uploaded = m.client.Stats()
		s.Sharing = len(m.ready)
	}
	return s
}

// HubReady reports the verified native package waiting to be installed.
// It is safe to call before the manager has been started.
func (m *Manager) HubReady() (tag string, ok bool) {
	if m == nil {
		return "", false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.ready[Hub]
	if c == nil || (c.release.Preview && m.settings.Channel != "beta") || !m.options.Newer(c.release.Tag, m.options.Current()) {
		return "", false
	}
	return c.release.Tag, true
}

// StickPackages returns the verified packages to offer a stick, best guess first.
func (m *Manager) StickPackages(id string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []string{}
	for _, board := range Boards {
		if c := m.ready[board]; c != nil && (!c.release.Preview || m.settings.Channel == "beta") && (m.boards[id] == "" || m.boards[id] == board) {
			out = append(out, board)
		}
	}
	return out
}

// StickPackage reads a cached package and verifies it again.
func (m *Manager) StickPackage(board string) ([]byte, uint64, error) {
	m.mu.Lock()
	c := m.ready[board]
	allowed := c != nil && (!c.release.Preview || m.settings.Channel == "beta")
	if !allowed || board == Hub {
		m.mu.Unlock()
		return nil, 0, errRelease
	}
	// Pin this reader before a new round can replace or expire its package.
	file, err := os.Open(c.path)
	m.mu.Unlock()
	if err != nil {
		return nil, 0, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, c.release.Size+1))
	if err != nil {
		return nil, 0, err
	}
	return data, c.release.Epoch, m.verify(&c.release, data)
}

func (m *Manager) Run(ctx context.Context) {
	defer func() {
		m.mu.Lock()
		if m.client != nil {
			m.client.Close()
			m.client = nil
		}
		m.mu.Unlock()
	}()
	m.restore()
	m.pruneCache(time.Now())
	// Leave the first minute to starting the phone services.
	next := time.NewTimer(time.Minute)
	refresh := time.NewTicker(feedEvery)
	defer next.Stop()
	defer refresh.Stop()
	for {
		download := false
		select {
		case <-ctx.Done():
			return
		case <-m.trigger:
			m.mu.Lock()
			download = m.manualDownload
			m.manualDownload = false
			m.mu.Unlock()
		case <-next.C:
		case <-refresh.C:
			m.pruneCache(time.Now())
			m.keepFeeds(ctx)
			continue
		}
		wait := checkEvery
		if err := m.round(ctx, download); err != nil {
			wait = retryAfter
		}
		next.Reset(wait)
	}
}

func (m *Manager) round(parent context.Context, download bool) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	m.mu.Lock()
	settings := m.settings
	m.checking, m.stop = true, cancel
	m.mu.Unlock()
	var failure error
	newest := map[string]*release{}
	for _, p := range m.products() {
		found, err := m.discover(ctx, p, settings)
		failure = errors.Join(failure, err)
		for i := range found {
			r := &found[i]
			if best := newest[r.Kind]; best == nil || m.newer(r, best) || r.Tag == best.Tag && r.Name == best.Name && best.Torrent == nil {
				if best != nil && r.Tag == best.Tag && r.Name == best.Name {
					r.Asset = r.Asset || best.Asset
					if r.Notes == "" {
						r.Notes = best.Notes
					}
				}
				newest[r.Kind] = r
			}
		}
	}
	m.mu.Lock()
	m.checking = false
	if ctx.Err() == nil && settings == m.settings {
		m.failed, m.checked = failure != nil, time.Now()
		m.latest = nil
		for _, kind := range append([]string{Hub}, Boards...) {
			if r := newest[kind]; r != nil {
				m.latest = append(m.latest, Published{Kind: kind, Tag: r.Tag, Epoch: r.Epoch, Notes: r.Notes})
			}
		}
	}
	m.mu.Unlock()
	for _, kind := range append([]string{Hub}, Boards...) {
		r := newest[kind]
		if r == nil || !m.wanted(r) {
			continue
		}
		m.mu.Lock()
		if ctx.Err() != nil || settings != m.settings {
			m.mu.Unlock()
			break
		}
		held := m.ready[kind]
		if held != nil && !m.newer(r, &held.release) {
			m.show(kind, "ready", &held.release)
			m.mu.Unlock()
			continue
		}
		m.show(kind, "available", r)
		m.mu.Unlock()
		if !settings.Auto && !download {
			continue
		}
		if err := m.fetch(ctx, r, settings); err != nil {
			failure = errors.Join(failure, err)
			m.mu.Lock()
			if ctx.Err() != nil || settings != m.settings {
				m.mu.Unlock()
				break
			}
			item := m.show(kind, "error", r)
			item.Error = "download"
			if errors.Is(err, errSignature) {
				item.Error = "signature"
			}
			m.mu.Unlock()
		}
	}
	m.mu.Lock()
	m.stop = nil
	m.mu.Unlock()
	if parent.Err() == nil && ctx.Err() != nil {
		return nil // superseded by new settings, whose round is already queued
	}
	return failure
}

func (m *Manager) products() (out []product) {
	if m.options.Native() {
		out = append(out, hubProduct)
	}
	if len(m.options.Sticks()) > 0 {
		out = append(out, stickProduct)
	}
	return out
}

func (m *Manager) wanted(r *release) bool {
	if r.Kind == Hub {
		return m.options.Newer(r.Tag, m.options.Current())
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.targets(r.Kind, r.Epoch) > 0
}

// show must be called with the lock held.
func (m *Manager) show(kind, phase string, r *release) *Item {
	item := &Item{Kind: kind, Phase: phase, Tag: r.Tag, Epoch: r.Epoch, Total: r.Size}
	if phase == "ready" {
		item.Done = r.Size
	}
	m.items[kind] = item
	return item
}

func (m *Manager) key(p product) (key [32]byte, err error) {
	get := m.options.StickKey
	if p == hubProduct {
		get = m.options.HubKey
	}
	public, err := get()
	if err == nil && len(public) != 32 {
		err = errSignature
	}
	if err == nil {
		key = [32]byte(public)
	}
	return key, err
}

// peers starts the BitTorrent client on first use.
func (m *Manager) peers() *btlite.Client {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.settings.P2P {
		return nil
	}
	if m.client == nil {
		client, err := m.bt()
		if err != nil {
			return nil
		}
		m.client = client
		for _, c := range m.ready {
			m.share(c)
		}
	}
	return m.client
}

func channels(s Settings) []string {
	if s.Channel == "beta" {
		return []string{"stable", "beta"}
	}
	return []string{"stable"}
}

// discover combines GitHub with the signed feed on the DHT. One working source
// is enough.
func (m *Manager) discover(ctx context.Context, p product, settings Settings) ([]release, error) {
	key, err := m.key(p)
	if err != nil {
		return nil, err
	}
	rows, failure := m.list(ctx, p)
	found, feeds := m.fromGitHub(p, rows)
	allowed := found[:0]
	for _, r := range found {
		if !r.Preview || settings.Channel == "beta" {
			allowed = append(allowed, r)
		}
	}
	found = allowed
	tags := map[string]bool{}
	for i := range found {
		r := &found[i]
		newest := true
		for j := range found {
			newest = newest && (found[j].Kind != r.Kind || !m.newer(&found[j], r))
		}
		if !newest || !feeds[r.Tag] || tags[r.Tag] {
			continue
		}
		tags[r.Tag] = true
		data, err := m.small(ctx, m.assetURL(p, r.Tag, p.feedName()), 4096)
		if err != nil {
			continue
		}
		channel := "stable"
		if r.Preview {
			channel = "beta"
		}
		if item, err := btlite.ParseItem(data, key, p.salt(channel)); err == nil {
			m.hold(item)
		}
	}
	bt := m.peers()
	for _, channel := range channels(settings) {
		salt := p.salt(channel)
		m.mu.Lock()
		item := m.feeds[salt]
		m.mu.Unlock()
		if bt != nil {
			look, cancel := context.WithTimeout(ctx, 40*time.Second)
			// Storing the newest item again keeps it alive for everyone else.
			if latest, err := bt.Feed(look, key, salt, item); err == nil {
				if latest != nil {
					item = latest
					m.hold(latest)
					failure = nil
				}
			}
			cancel()
		}
		if item != nil {
			found = append(found, m.fromFeed(p, item, channel)...)
		}
	}
	return found, failure
}

func (m *Manager) hold(item *btlite.Item) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if held := m.feeds[item.Salt]; held == nil || item.Seq > held.Seq {
		m.feeds[item.Salt] = item
	}
}

func (m *Manager) keepFeeds(ctx context.Context) {
	m.mu.Lock()
	client, held := m.client, make([]*btlite.Item, 0, len(m.feeds))
	for _, item := range m.feeds {
		held = append(held, item)
	}
	m.mu.Unlock()
	if client == nil {
		return
	}
	for _, item := range held {
		look, cancel := context.WithTimeout(ctx, 40*time.Second)
		if latest, err := client.Feed(look, item.Key, item.Salt, item); err == nil && latest != nil {
			m.hold(latest)
		}
		cancel()
	}
}

func (m *Manager) fetch(ctx context.Context, r *release, settings Settings) error {
	p := stickProduct
	if r.Kind == Hub {
		p = hubProduct
	}
	dir := m.path(r.Kind)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if !realDirectory(dir) {
		return errRelease
	}
	part := filepath.Join(dir, "download.part")
	if info, err := os.Lstat(part); err == nil && info.Mode().IsRegular() {
		if err := os.Remove(part); err != nil {
			return err
		}
	}
	file, err := os.OpenFile(part, os.O_CREATE|os.O_RDWR|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer os.Remove(part)
	defer file.Close()
	if r.Kind == Hub && r.Sig == nil {
		if r.Sig, err = m.small(ctx, m.assetURL(p, r.Tag, r.Name+".sig"), 512); err != nil {
			return err
		}
	}
	bt := m.peers()
	torrent := settings.P2P && bt != nil && r.Torrent != nil
	sources := []string{}
	if r.Asset {
		sources = append(sources, "github")
	}
	if torrent {
		sources = append(sources, "bt")
	}
	if !r.Asset || torrent {
		// A second try over HTTPS: the address is fixed even if the listing failed.
		sources = append(sources, "github")
	}
	err = errRelease
	for i, source := range sources {
		progress := func(done int64) {
			m.mu.Lock()
			if item := m.items[r.Kind]; item != nil && item.Tag == r.Tag && item.Phase == "downloading" {
				item.Done = done
			}
			m.mu.Unlock()
		}
		m.mu.Lock()
		if ctx.Err() != nil || settings != m.settings {
			m.mu.Unlock()
			return context.Canceled
		}
		m.show(r.Kind, "downloading", r).Via = source
		m.mu.Unlock()
		if source == "bt" {
			err = m.overBT(ctx, bt, r, file, progress)
		} else {
			err = m.overHTTP(ctx, p, r, file, torrent && i == 0, progress)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			continue
		}
		m.mu.Lock()
		if ctx.Err() != nil || settings != m.settings {
			m.mu.Unlock()
			return context.Canceled
		}
		item := m.show(r.Kind, "verifying", r)
		item.Via, item.Done = source, r.Size
		m.mu.Unlock()
		if err = m.accept(r, file, part); err == nil {
			return nil
		}
	}
	return err
}

// accept moves a verified download into the cache and drops older ones.
func (m *Manager) accept(r *release, file *os.File, part string) error {
	data := make([]byte, r.Size)
	if _, err := file.ReadAt(data, 0); err != nil {
		return err
	}
	if err := m.verify(r, data); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	dir := m.path(r.Kind, r.Tag)
	if err := m.removeCache(r.Kind, r.Tag, time.Time{}); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, r.Name)
	if r.Kind == Hub {
		if err := os.WriteFile(path+".sig", r.Sig, 0o600); err != nil {
			return err
		}
	}
	// GitHub may mark a release as prerelease without any hint in its tag.
	// Preserve that decision across restarts and require provenance for sticks.
	if r.Kind != Hub {
		channel := "stable"
		if r.Preview {
			channel = "beta"
		}
		if err := os.WriteFile(filepath.Join(dir, "channel"), []byte(channel), 0600); err != nil {
			return err
		}
	}
	if err := os.Rename(part, path); err != nil {
		return err
	}
	return m.keep(r, path, data)
}

func (m *Manager) keep(r *release, path string, data []byte) error {
	info, err := btlite.Build(r.Name, r.Size, bytes.NewReader(data))
	if err != nil {
		return err
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	next := &cached{release: *r, path: path, file: file, hash: info.Hash()}
	m.mu.Lock()
	defer m.mu.Unlock()
	if r.Preview && m.settings.Channel != "beta" {
		file.Close()
		return errRelease
	}
	if old := m.ready[r.Kind]; old != nil {
		if m.client != nil {
			m.client.Remove(old.hash)
		}
		old.file.Close()
		if old.release.Tag != r.Tag {
			_ = m.removeCache(r.Kind, old.release.Tag, time.Time{})
		}
	}
	m.ready[r.Kind] = next
	m.show(r.Kind, "ready", r)
	if m.client != nil {
		m.client.Seed(info, file)
	}
	return nil
}

// share must be called with the lock held.
func (m *Manager) share(c *cached) {
	if info, err := btlite.Build(c.release.Name, c.release.Size, c.file); err == nil {
		m.client.Seed(info, c.file)
	}
}

// restore verifies packages left by an earlier run before using them.
func (m *Manager) restore() {
	for _, kind := range append([]string{Hub}, Boards...) {
		if !realDirectory(m.path(kind)) {
			continue
		}
		tags, _ := os.ReadDir(m.path(kind))
		var best *release
		var path string
		var content []byte
		for _, tag := range tags {
			dir := m.path(kind, tag.Name())
			if !tag.IsDir() || !releaseTag.MatchString(tag.Name()) {
				continue
			}
			r, data := m.load(kind, tag.Name())
			m.mu.Lock()
			optedIn := m.settings.Channel == "beta"
			m.mu.Unlock()
			if r != nil && r.Preview && !optedIn {
				continue
			}
			if r == nil || best != nil && !m.newer(r, best) {
				continue
			}
			best, path, content = r, filepath.Join(dir, r.Name), data
		}
		if best != nil {
			_ = m.keep(best, path, content)
		}
	}
}

func (m *Manager) load(kind, tag string) (*release, []byte) {
	files, _ := os.ReadDir(m.path(kind, tag))
	for _, file := range files {
		info, err := file.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		p := stickProduct
		r := &release{Kind: kind, Tag: tag, Preview: previewTag.MatchString(tag), Name: file.Name(), Size: info.Size()}
		if kind == Hub {
			p = hubProduct
			r.Sig, _ = os.ReadFile(m.path(kind, tag, r.Name+".sig"))
		} else {
			channel, _ := os.ReadFile(m.path(kind, tag, "channel"))
			// Older caches have no channel marker. They must be rediscovered.
			if string(channel) != "stable" && string(channel) != "beta" {
				continue
			}
			r.Preview = r.Preview || string(channel) == "beta"
		}
		if !m.acceptable(p, r) || r.Kind != kind {
			continue
		}
		if data, err := os.ReadFile(m.path(kind, tag, r.Name)); err == nil && m.verify(r, data) == nil {
			return r, data
		}
	}
	return nil, nil
}
