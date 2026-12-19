// SPDX-License-Identifier: AGPL-3.0-only
package nassimhubnode

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCleanInterruptedImports(t *testing.T) {
	base := t.TempDir()
	d := filepath.Join(base, "r-1.2.3")
	if err := os.Mkdir(d, 0700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	old := now.Add(-25 * time.Hour)
	keep := []string{releaseManifestName, releaseArtifactName, releaseMetaName, ".artifact-10", ".artifact-other", "payload.part"}
	for _, name := range append(keep, ".artifact-1234") {
		p := filepath.Join(d, name)
		if err := os.WriteFile(p, []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
		if name != ".artifact-10" {
			if err := os.Chtimes(p, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	if os.Symlink(releaseArtifactName, filepath.Join(d, ".artifact-99")) == nil {
		keep = append(keep, ".artifact-99")
	}
	if _, err := OpenNodeReleaseStore(NodeReleaseStoreOptions{Dir: base, Now: func() time.Time { return now }}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(d, ".artifact-1234")); !os.IsNotExist(err) {
		t.Fatal("stale import not reclaimed")
	}
	for _, name := range keep {
		if _, err := os.Lstat(filepath.Join(d, name)); err != nil {
			t.Fatal(name, err)
		}
	}
}
