// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/autoupdate"
	"github.com/human-agent65535/modemdeck/internal/rustsimbt"
	"github.com/human-agent65535/modemdeck/internal/rustsimlan"
)

func testUpdates(t *testing.T, epoch uint64) *autoupdate.Manager {
	t.Helper()
	key := ed25519.NewKeyFromSeed(make([]byte, 32))
	dir := t.TempDir()
	for _, board := range autoupdate.Boards {
		payload := []byte(board)
		sum := sha256.Sum256(payload)
		manifest, _ := json.Marshal(map[string]any{"kind": "application", "board": board, "epoch": epoch,
			"files": []any{map[string]any{"bytes": len(payload), "sha256": hex.EncodeToString(sum[:])}}})
		data := append(binary.BigEndian.AppendUint32([]byte("RSHAPP01"), uint32(len(manifest))), manifest...)
		data = append(append(data, ed25519.Sign(key, append([]byte("RustSimHub.AppManifest.v1\x00"), manifest...))...), payload...)
		path := filepath.Join(dir, board, "fw", fmt.Sprintf("rustsimhub-%s-%d.rshapp", board, epoch))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(filepath.Dir(path), "channel"), []byte("stable"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	public := func() (ed25519.PublicKey, error) { return key.Public().(ed25519.PublicKey), nil }
	m, err := autoupdate.New(autoupdate.Options{Dir: dir, Arch: "arm64", Current: func() string { return "v1.0.0" }, Native: func() bool { return false },
		Sticks: func() []autoupdate.Stick { return []autoupdate.Stick{{ID: "a", Version: 1}, {ID: "b", Version: 1}} }, ValidTag: nativeTag.MatchString, Newer: isForward, HubKey: public, StickKey: public})
	if err != nil {
		t.Fatal(err)
	}
	go m.Run(t.Context())
	for end := time.Now().Add(5 * time.Second); len(m.StickPackages("a")) != 2; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("cache was not restored")
		}
	}
	return m
}

func TestCachedPackageFindsTheBoardOnceAndNeverRepeatsASubmission(t *testing.T) {
	m := testUpdates(t, 9)
	calls := []string{}
	send := func(reply error) func(context.Context, []byte, string) (rustsimlan.UpdateReceipt, error) {
		return func(_ context.Context, data []byte, manifest string) (rustsimlan.UpdateReceipt, error) {
			board := "ufi003-v02"
			if strings.HasSuffix(string(data), "ufi001c") {
				board = "ufi001c"
			}
			calls = append(calls, board+manifest)
			if reply == nil && board != "ufi001c" {
				return rustsimlan.UpdateReceipt{}, rustsimlan.ErrWrongPackage
			}
			return rustsimlan.UpdateReceipt{Epoch: 9}, reply
		}
	}
	in := cachedUpdate{ID: "a", Target: rustsimbt.UpdateTarget{Installed: 1}}
	if _, err := installCached(t.Context(), m, in, send(rustsimlan.ErrDenied)); err == nil || len(calls) != 1 {
		t.Fatal("a refused login was repeated", calls)
	}
	calls = nil
	got, err := installCached(t.Context(), m, in, send(nil))
	if err != nil || got.Board != "ufi001c" || len(calls) != 2 {
		t.Fatal(got, err, calls)
	}
	calls = nil
	if _, err = installCached(t.Context(), m, in, send(nil)); err != nil || len(calls) != 1 {
		t.Fatal("the known board should be used directly", calls)
	}
	calls = nil
	in.Manifest, in.Board = "m", "ufi003-v02"
	if _, err = installCached(t.Context(), m, in, send(rustsimlan.ErrProtocol)); err == nil || len(calls) != 1 {
		t.Fatal("an uncertain submission was repeated", calls)
	}
	calls = nil
	in = cachedUpdate{ID: "b", Target: rustsimbt.UpdateTarget{Installed: 9}}
	if _, err = installCached(t.Context(), m, in, send(nil)); err != errStickCurrent || len(calls) != 0 {
		t.Fatal("offered an installed version", calls)
	}
}

func TestAutoUpdateEndpoint(t *testing.T) {
	a, _, _, _ := scheduledSMSTestAPI(t)
	call := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		a.autoUpdate(w, newHomeSIMJSONRequest("POST", "/api/v1/settings/hub/auto-update", strings.NewReader(body)))
		return w
	}
	if w := call(`{"action":"status"}`); w.Code != 503 {
		t.Fatal(w.Code)
	}
	a.updates.Store(testUpdates(t, 9))
	for body, code := range map[string]int{`{"action":"status"}`: 200, `{"action":"install"}`: 400, `{"action":"settings"}`: 400,
		`{"action":"settings","settings":{"channel":"other"}}`: 400, `{"action":"settings","settings":{"channel":"beta","auto":false,"p2p":false}}`: 200} {
		if w := call(body); w.Code != code {
			t.Fatal(body, w.Code, w.Body)
		}
	}
	var state struct {
		Settings autoupdate.Settings
		Current  string
	}
	if json.Unmarshal(call(`{"action":"status"}`).Body.Bytes(), &state) != nil || state.Settings.Channel != "beta" || state.Settings.Auto || state.Current == "" {
		t.Fatal(state)
	}
}
