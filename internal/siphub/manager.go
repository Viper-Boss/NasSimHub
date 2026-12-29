package siphub

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/human-agent65535/modemdeck/internal/airsimgw"
)

var ErrSettingsBusy = errors.New("SIP calls or another configuration update are active")
var ErrSettingsStale = errors.New("SIP configuration was changed by another administrator")

type EndpointStatus struct {
	Number   string   `json:"number"`
	State    string   `json:"state"`
	Activity string   `json:"activity"`
	Lines    []string `json:"lines,omitempty"`
}

type Snapshot struct {
	Configuration Configuration    `json:"configuration"`
	Revision      string           `json:"revision"`
	Connected     bool             `json:"connected"`
	Endpoints     []EndpointStatus `json:"endpoints"`
	Plans         []RingPreview    `json:"plans"`
}

// Manager owns an optional dedicated local Asterisk instance. Its two
// includes and the policy JSON live in the same atomically selected generation.
// The deployed PBX reads includes through state/current.
type Manager struct {
	mu       sync.Mutex
	root     string
	ari      *ariClient
	backend  airsimgw.Backend
	logger   *slog.Logger
	config   Configuration
	revision string
	ctx      context.Context
	cancel   context.CancelFunc
	done     chan struct{}
	gateway  *Gateway
}

func NewManager(root string, initial Configuration, backend airsimgw.Backend, ariURL, user, password string, logger *slog.Logger) (*Manager, error) {
	if backend == nil {
		return nil, errors.New("SIP requires cellular call backend")
	}
	if logger == nil {
		logger = slog.Default()
	}
	ari, err := newARI(ariURL, user, password)
	if err != nil {
		return nil, err
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("SIP state must be a private directory")
	}
	m := &Manager{root: root, ari: ari, backend: backend, logger: logger}
	revision, err := os.Readlink(filepath.Join(root, "current"))
	if errors.Is(err, os.ErrNotExist) {
		initial.Enabled = false
		revision, err = m.stage(initial)
		if err == nil {
			err = m.selectGeneration(revision)
		}
	}
	if err != nil {
		return nil, err
	}
	if !validGeneration(revision) {
		return nil, errors.New("invalid SIP generation")
	}
	config, err := Load(filepath.Join(root, revision, "config.json"))
	if err != nil {
		return nil, err
	}
	m.config, m.revision = config, revision
	return m, nil
}

func validGeneration(name string) bool {
	if !strings.HasPrefix(name, "generation-") {
		return false
	}
	id, err := uuid.Parse(strings.TrimPrefix(name, "generation-"))
	return err == nil && name == "generation-"+id.String()
}

func (m *Manager) stage(config Configuration) (string, error) {
	revision := "generation-" + uuid.NewString()
	directory := filepath.Join(m.root, revision)
	if err := WriteAsteriskFiles(config, directory); err != nil {
		return "", err
	}
	ok := false
	defer func() {
		if !ok {
			m.removeGeneration(revision)
		}
	}()
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return "", err
	}
	// Do not activate a generation that the bounded startup reader cannot load.
	if len(data) > 256<<10 {
		return "", ErrInvalidConfig
	}
	file, err := os.OpenFile(filepath.Join(directory, "config.json"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	_, writeErr := file.Write(data)
	if err = errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return "", err
	}
	ok = true
	return revision, nil
}

func (m *Manager) selectGeneration(revision string) error {
	if !validGeneration(revision) {
		return errors.New("invalid SIP generation")
	}
	path := filepath.Join(m.root, ".current-"+uuid.NewString())
	if err := os.Symlink(revision, path); err != nil {
		return err
	}
	defer os.Remove(path)
	return os.Rename(path, filepath.Join(m.root, "current"))
}

func (m *Manager) removeGeneration(revision string) {
	if !validGeneration(revision) {
		return
	}
	path := filepath.Join(m.root, revision)
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return
	}
	for _, name := range []string{"config.json", "pjsip_nassimhub.conf", "extensions_nassimhub.conf"} {
		_ = os.Remove(filepath.Join(path, name))
	}
	_ = os.Remove(path)
}

func (m *Manager) Start(ctx context.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ctx = ctx
	m.startGateway()
}

func (m *Manager) startGateway() {
	if m.ctx == nil || m.ctx.Err() != nil || !m.config.Enabled {
		return
	}
	ctx, cancel := context.WithCancel(m.ctx)
	g := &Gateway{config: m.config, backend: m.backend, ari: m.ari, logger: m.logger, busy: make(map[string]bool), channels: make(map[string]*phoneLeg)}
	m.gateway, m.cancel = g, cancel
	done := make(chan struct{})
	m.done = done
	go func() { defer close(done); _ = g.Serve(ctx) }()
}

func (m *Manager) stopGateway() {
	if m.cancel != nil {
		m.cancel()
		<-m.done
	}
	m.gateway, m.cancel, m.done = nil, nil, nil
}

func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopGateway()
}

func (m *Manager) Snapshot(ctx context.Context) Snapshot {
	m.mu.Lock()
	result := Snapshot{Configuration: m.config.Redacted(), Revision: m.revision, Endpoints: []EndpointStatus{}}
	g := m.gateway
	if m.gateway != nil {
		result.Connected = m.gateway.connected.Load()
	}
	m.mu.Unlock()
	now := time.Now()
	for _, r := range result.Configuration.Lines {
		result.Plans = append(result.Plans, r.preview(now))
	}
	result.Endpoints = m.endpointStates(ctx, result.Configuration, g)
	return result
}

func (m *Manager) reload(ctx context.Context) error {
	if err := m.ari.request(ctx, http.MethodPut, "/asterisk/modules/res_pjsip.so", nil, nil); err != nil {
		return err
	}
	return m.ari.request(ctx, http.MethodPut, "/asterisk/modules/pbx_config.so", nil, nil)
}

// Apply preserves existing passwords when the client leaves them empty.
// For new extensions it generates a random per-phone credential; these
// returned credentials can be shown once by the administrator interface.
// Changes only take effect when the PBX accepted both configuration reloads.
func (m *Manager) Apply(ctx context.Context, revision string, config Configuration) (map[string]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if revision != m.revision {
		return nil, ErrSettingsStale
	}
	config = config.clone()
	issued := map[string]string{}
	for i := range config.Extensions {
		phone := &config.Extensions[i]
		if phone.Password != "" {
			issued[phone.Number] = phone.Password
			continue
		}
		if old, ok := m.config.Extension(phone.Number); ok {
			phone.Password = old.Password
			continue
		}
		value := make([]byte, 24)
		if _, err := rand.Read(value); err != nil {
			return nil, err
		}
		phone.Password = hex.EncodeToString(value)
		issued[phone.Number] = phone.Password
	}
	if err := config.Validate(); err != nil {
		return nil, err
	}
	if m.gateway != nil {
		if !m.gateway.pause() {
			return nil, ErrSettingsBusy
		}
		defer func() {
			if m.gateway != nil {
				m.gateway.resume()
			}
		}()
	}
	var channels []ariChannel
	if err := m.ari.request(ctx, http.MethodGet, "/channels", nil, &channels); err != nil {
		return nil, err
	}
	if len(channels) > 0 {
		return nil, ErrSettingsBusy
	}
	next, err := m.stage(config)
	if err != nil {
		return nil, err
	}
	old := m.revision
	if err = m.selectGeneration(next); err != nil {
		m.removeGeneration(next)
		return nil, err
	}
	m.stopGateway()
	// A cancelled HTTP request must not interrupt rollback after the new
	// symlink has been selected.
	if err = m.reload(ctx); err != nil {
		rollbackCtx, cancel := context.WithTimeout(context.Background(), m.ari.http.Timeout*3)
		defer cancel()
		restoreErr := m.selectGeneration(old)
		if restoreErr == nil {
			restoreErr = m.reload(rollbackCtx)
		}
		if restoreErr != nil {
			return nil, fmt.Errorf("SIP reload failed and rollback needs attention: %w", errors.Join(err, restoreErr))
		}
		m.removeGeneration(next)
		m.startGateway()
		return nil, err
	}
	m.config, m.revision = config, next
	m.startGateway()
	// Keep the previous generation available for manual recovery. Only
	// remove generations produced by this manager, never external files.
	if entries, readErr := os.ReadDir(m.root); readErr == nil {
		for _, entry := range entries {
			if entry.Name() != old && entry.Name() != next && validGeneration(entry.Name()) {
				m.removeGeneration(entry.Name())
			}
		}
	}
	return issued, nil
}
