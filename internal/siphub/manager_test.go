package siphub

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestManagerRollback(t *testing.T) {
	var mu sync.Mutex
	var failNext bool
	// Use a real loopback HTTP listener for the ARI control contract.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ari/channels", "/ari/endpoints/PJSIP":
			_, _ = w.Write([]byte("[]"))
		case "/ari/asterisk/modules/res_pjsip.so":
			w.WriteHeader(http.StatusNoContent)
		case "/ari/asterisk/modules/pbx_config.so":
			mu.Lock()
			defer mu.Unlock()
			if failNext {
				failNext = false
				w.WriteHeader(http.StatusInternalServerError)
			} else {
				w.WriteHeader(http.StatusNoContent)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	root := filepath.Join(t.TempDir(), "state")
	backend := &integrationBackend{}
	m, err := NewManager(root, house(), backend, server.URL+"/ari", "fixture", "fixture-secret", nil)
	if err != nil {
		t.Fatal(err)
	}
	before := m.Snapshot(context.Background())
	config := before.Configuration
	config.Enabled = true
	config.Extensions[0].Name = "new room"
	mu.Lock()
	failNext = true
	mu.Unlock()
	if _, err := m.Apply(context.Background(), before.Revision, config); err == nil {
		t.Fatal("failed reload accepted")
	}
	current, err := os.Readlink(filepath.Join(root, "current"))
	if err != nil || current != before.Revision {
		t.Fatal("previous generation was not restored", current, err)
	}
	old, err := Load(filepath.Join(root, current, "config.json"))
	if err != nil || old.Enabled || old.Extensions[0].Name == "new room" || old.Extensions[0].Password != house().Extensions[0].Password {
		t.Fatal("previous credentials or policy changed", err)
	}
	if _, err := m.Apply(context.Background(), before.Revision, config); err != nil {
		t.Fatal("valid retry failed", err)
	}
	after := m.Snapshot(context.Background())
	if !after.Configuration.Enabled || after.Revision == before.Revision {
		t.Fatal("settings were not promoted")
	}
	if _, err := m.Apply(context.Background(), before.Revision, config); !errors.Is(err, ErrSettingsStale) {
		t.Fatal("stale editor was accepted", err)
	}
}
