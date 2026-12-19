// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestBoundedNodeLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), nknNodeLogFile)
	w, err := openNodeLog(path)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	for _, p := range [][]byte{bytes.Repeat([]byte{'a'}, nknNodeLogMaxBytes+20), []byte("fresh")} {
		if n, err := w.Write(p); err != nil || n != len(p) {
			t.Fatalf("write: %d %v", n, err)
		}
		info, err := os.Stat(path)
		if err != nil || info.Size() > nknNodeLogMaxBytes {
			t.Fatal("unbounded node log")
		}
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "fresh" {
		t.Fatalf("rotation failed: %v", err)
	}
}
func TestNodeLogLeavesReplacementAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), nknNodeLogFile)
	w, err := openNodeLog(path)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	w.size = nknNodeLogMaxBytes
	if err := os.Rename(path, path+".old"); err != nil {
		t.Skip(err)
	}
	if err := os.WriteFile(path, []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	if n, err := w.Write([]byte("child")); err != nil || n != 5 {
		t.Fatal("lost pipe")
	}
	if got, _ := os.ReadFile(path); string(got) != "replacement" {
		t.Fatal("deleted new log")
	}
}
