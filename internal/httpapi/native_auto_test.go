package httpapi

import (
	"encoding/json"
	"github.com/human-agent65535/modemdeck/internal/autoupdate"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAutoCandidate(t *testing.T) {
	now := time.Now()
	good := autoupdate.Status{Checked: now, Settings: autoupdate.Settings{InstallHub: true, Auto: true, Channel: "stable"}, Latest: []autoupdate.Published{{Kind: "hub", Tag: "v1.229.0"}}}
	if !autoCandidate(good, "v1.229.0", "v1.228.0", now) {
		t.Fatal("stable")
	}
	for _, alter := range []func(*autoupdate.Status){
		func(s *autoupdate.Status) { s.Settings.InstallHub = false },
		func(s *autoupdate.Status) { s.Settings.Auto = false },
		func(s *autoupdate.Status) { s.Settings.Channel = "beta" },
		func(s *autoupdate.Status) { s.Checking = true },
		func(s *autoupdate.Status) { s.Checked = now.Add(-7 * time.Hour) },
		func(s *autoupdate.Status) { s.Latest = nil },
	} {
		s := good
		alter(&s)
		if autoCandidate(s, "v1.229.0", "v1.228.0", now) {
			t.Fatal(s)
		}
	}
	for _, tag := range []string{"v1.229.0-rc.1", "v1.228.0", "v1.227.0", "bad"} {
		good.Latest[0].Tag = tag
		if autoCandidate(good, tag, "v1.228.0", now) {
			t.Fatal(tag)
		}
	}
}
func TestNativeGuardAcrossRestart(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "data")
	guard := filepath.Join(dir, "updates", "native-attempt.json")
	tag := "v1.229.0"
	if blockedNative(guard, tag, root) || submitOnce(guard, dir, tag) != nil {
		t.Fatal("first install")
	}
	if queueNative(dir, "v1.230.0") == nil {
		t.Fatal("overwrote existing install")
	}
	request := filepath.Join(dir, "native-request.json")
	var job struct {
		Tag     string
		Created int64
	}
	b, err := os.ReadFile(request)
	if err != nil || json.Unmarshal(b, &job) != nil || job.Tag != tag || job.Created == 0 {
		t.Fatal("request")
	}
	if err = os.Remove(request); err != nil {
		t.Fatal(err)
	}
	if !blockedNative(guard, tag, root) || blockedNative(guard, "v1.230.0", root) {
		t.Fatal("lost guard")
	}
	if err = writeHomeSIMJSON(filepath.Join(root, "native-status.json"), installerStatus{Tag: "v1.230.0", Status: "rollback"}); err != nil {
		t.Fatal(err)
	}
	if !blockedNative(guard, "v1.230.0", root) || blockedNative(guard, "v1.231.0", root) {
		t.Fatal("rollback handling")
	}
	if err = writeHomeSIMJSON(filepath.Join(root, "native-status.json"), installerStatus{Tag: "v1.230.0", Status: "rollback_failed"}); err != nil {
		t.Fatal(err)
	}
	if !blockedNative(guard, "v1.231.0", root) {
		t.Fatal("unsafe after rollback failure")
	}
}
func TestNativePredecessors(t *testing.T) {
	root := t.TempDir()
	current := filepath.Join(root, "current")
	var prev string
	for _, tag := range []string{"v1.225.0", "v1.226.0", "v1.227.0", "v1.228.0"} {
		dir := filepath.Join(root, "releases", "native-"+tag+"-1")
		if err := os.MkdirAll(filepath.Join(dir, "web"), 0700); err != nil {
			t.Fatal(err)
		}
		for name, value := range map[string]string{"PREVIOUS": prev, "NATIVE_VERSION": tag, "web/index.html": "ok", "modemdeck": "ok"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0600); err != nil {
				t.Fatal(err)
			}
		}
		prev = dir
	}
	if err := os.Symlink(prev, current); err != nil {
		t.Fatal(err)
	}
	if tags := previousTags(root); len(tags) != 2 || tags[0] != "v1.227.0" || tags[1] != "v1.226.0" {
		t.Fatal(tags)
	}
	if err := os.WriteFile(filepath.Join(prev, "PREVIOUS"), []byte(root), 0600); err != nil {
		t.Fatal(err)
	}
	if len(previousTags(root)) != 0 {
		t.Fatal("followed external path")
	}
}
