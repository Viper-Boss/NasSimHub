// SPDX-License-Identifier: AGPL-3.0-only
package autoupdate

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestExpireCacheProtectsPendingAndNeededPackages(t *testing.T) {
	f := setup(t)
	f.native = true
	f.sticks = []Stick{{"paired", 5}}
	m := f.manager
	// Isolate the sibling native-request.json from other test fixtures.
	m.options.Dir = filepath.Join(t.TempDir(), "updates")
	_, assets := hubAssets("v2")
	f.github.publish(hubProduct, "v2", false, assets...)
	stick := stickBundle(testKey(2), "ufi001c", 6, []byte("signed"))
	f.github.publish(stickProduct, "app-6", false, asset{"rustsimhub-ufi001c-6.rshapp", stick})
	if err := m.round(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	hubPath, stickPath := m.ready[Hub].path, m.ready["ufi001c"].path
	future := time.Now().Add(cacheLifetime + time.Hour)
	m.pruneCache(future)
	if _, ok := m.HubReady(); !ok || len(m.StickPackages("paired")) != 1 {
		t.Fatal("still-needed signed packages expired")
	}
	f.current, f.sticks[0].Version = "v2", 6
	m.pruneCache(time.Now())
	if len(m.ready) != 2 {
		t.Fatal("recent cache expired")
	}
	request := m.path("..", "native-request.json")
	if err := os.WriteFile(request, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	m.pruneCache(future)
	if _, err := os.Stat(stickPath); !os.IsNotExist(err) || m.ready["ufi001c"] != nil {
		t.Fatal("unused package was retained", err)
	}
	if _, err := os.Stat(hubPath); err != nil {
		t.Fatal("installer's package removed", err)
	}
	if err := os.Remove(request); err != nil {
		t.Fatal(err)
	}
	m.pruneCache(future)
	if _, err := os.Stat(hubPath + ".sig"); !os.IsNotExist(err) || len(m.ready) != 0 {
		t.Fatal("installed package or signature was retained", err)
	}
}

func TestCacheSweepOnlyTouchesOwnedRegularFiles(t *testing.T) {
	m := setup(t).manager
	put := func(parts ...string) string {
		t.Helper()
		path := m.path(parts...)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("untouched"), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	partial := put(Hub, "download.part")
	settings := put("settings.json.tmp")
	old := put("ufi001c", "app-2", "rustsimhub-ufi001c-2.rshapp")
	if err := os.WriteFile(m.path("ufi001c", "app-2", "channel"), []byte("stable"), 0600); err != nil {
		t.Fatal(err)
	}
	unmarked := put("ufi001c", "app-1", "rustsimhub-ufi001c-1.rshapp")
	foreign := put(Hub, "v5", "archive.db")
	unrelated := put(Hub, "notes")
	outside := put("elsewhere", "download.part")
	if err := os.Symlink(filepath.Dir(outside), m.path("ufi003-v02")); err != nil {
		t.Skip(err)
	}
	if err := os.Symlink(filepath.Dir(outside), m.path(Hub, "v6")); err != nil {
		t.Fatal(err)
	}
	m.restore()
	m.pruneCache(time.Now())
	for _, path := range []string{partial, settings, old} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal("fresh temporary file removed", err)
		}
	}
	m.pruneCache(time.Now().Add(cacheLifetime + time.Hour))
	for _, path := range []string{partial, settings, old} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("expired cache remained", path, err)
		}
	}
	for _, path := range []string{foreign, unrelated, outside, unmarked, m.path(Hub, "v6")} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal("unrelated path removed", err)
		}
	}
}
