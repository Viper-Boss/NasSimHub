// SPDX-License-Identifier: AGPL-3.0-only
package autoupdate

import (
	"errors"
	"os"
	"time"
)

const (
	partialLifetime   = 24 * time.Hour
	cacheLifetime     = 7 * 24 * time.Hour
	maxExpiredPerKind = 4
)

func realDirectory(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir()
}

// Never recurse into the service's cache. A package directory contains one
// archive and at most a channel marker or detached signature. A foreign file,
// nested directory or link means we cannot safely claim the directory.
func (m *Manager) removeCache(kind, tag string, cutoff time.Time) error {
	if !releaseTag.MatchString(tag) || !realDirectory(m.options.Dir) || !realDirectory(m.path(kind)) {
		return errRelease
	}
	if kind == Hub {
		// The out-of-process native installer may still be copying this pair.
		if _, err := os.Lstat(m.path("..", "native-request.json")); !errors.Is(err, os.ErrNotExist) {
			return errRelease
		}
	}
	dir := m.path(kind, tag)
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !info.IsDir() {
		return errRelease
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	files, err := os.ReadDir(dir)
	if err != nil || len(files) > 2 {
		return errRelease
	}
	marked := false
	for _, entry := range files {
		name := entry.Name()
		file, err := root.Lstat(name)
		if err != nil || !file.Mode().IsRegular() || (!cutoff.IsZero() && file.ModTime().After(cutoff)) {
			return errRelease
		}
		if kind == Hub {
			if !m.options.ValidTag(tag) || (name != hubName(m.options.Arch) && name != hubName(m.options.Arch)+".sig") {
				return errRelease
			}
			if name == hubName(m.options.Arch)+".sig" {
				marked = true
			}
		} else if name == "channel" {
			if file.Size() > 6 {
				return errRelease
			}
			marker, err := root.ReadFile(name)
			if err != nil || (string(marker) != "stable" && string(marker) != "beta") {
				return errRelease
			}
			marked = true
		} else {
			match := stickName.FindStringSubmatch(name)
			if match == nil || match[1] != kind {
				return errRelease
			}
		}
	}
	// The worker writes the signature/channel before renaming download.part.
	// Only an explicit replacement can migrate an older unmarked cache.
	if !marked && (!cutoff.IsZero() || len(files) > 1) {
		return errRelease
	}
	for _, entry := range files {
		if err := root.Remove(entry.Name()); err != nil {
			return err
		}
	}
	return os.Remove(dir)
}

func expirePartial(path string, now time.Time) {
	info, err := os.Lstat(path)
	if err == nil && info.Mode().IsRegular() && now.Sub(info.ModTime()) >= partialLifetime {
		_ = os.Remove(path)
	}
}

// Called by the single download worker between rounds. Never expire an
// installable package while a device still needs it, even if GitHub is down.
func (m *Manager) pruneCache(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !realDirectory(m.options.Dir) {
		return
	}
	expirePartial(m.path("settings.json.tmp"), now)
	for _, kind := range append([]string{Hub}, Boards...) {
		if !realDirectory(m.path(kind)) {
			continue
		}
		expirePartial(m.path(kind, "download.part"), now)
		tags, _ := os.ReadDir(m.path(kind))
		removed := 0
		for _, tag := range tags {
			if removed >= maxExpiredPerKind {
				break
			}
			if !tag.IsDir() {
				continue
			}
			c := m.ready[kind]
			active := c != nil && c.release.Tag == tag.Name()
			if active && (kind == Hub && m.options.Newer(c.release.Tag, m.options.Current()) ||
				kind != Hub && m.targets(kind, c.release.Epoch) > 0) {
				continue
			}
			if err := m.removeCache(kind, tag.Name(), now.Add(-cacheLifetime)); err != nil {
				continue
			}
			removed++
			if !active {
				continue
			}
			if m.client != nil {
				m.client.Remove(c.hash)
			}
			c.file.Close()
			delete(m.ready, kind)
			if item := m.items[kind]; item != nil && item.Tag == tag.Name() {
				delete(m.items, kind)
			}
		}
	}
}
