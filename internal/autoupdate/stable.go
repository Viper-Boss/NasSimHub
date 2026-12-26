// SPDX-License-Identifier: AGPL-3.0-only
package autoupdate

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
)

// StableStick requires a fresh public release listing and an exact asset digest.
// Restored cache metadata, a beta feed or a locally uploaded file is insufficient.
func (m *Manager) StableStick(ctx context.Context, board string, installed uint64) ([]byte, uint64, string, error) {
	rows, err := m.list(ctx, stickProduct)
	if err != nil {
		return nil, 0, "", err
	}
	releases, _ := m.fromGitHub(stickProduct, rows)
	var best *release
	for i := range releases {
		r := &releases[i]
		if r.Kind == board && !r.Preview && r.Asset && len(r.SHA256) == 32 && r.Epoch > installed && (best == nil || r.Epoch > best.Epoch) {
			best = r
		}
	}
	if best == nil {
		return nil, 0, "", nil
	}
	return m.stableBytes(ctx, best)
}

// StableSet pins all board variants to one public, non-preview release.
// A partially published release must never advance just one board type.
type StableSet struct {
	Tag     string
	Epoch   uint64
	Digests map[string]string
	files   []release
}

func (m *Manager) StableSet(ctx context.Context, installed uint64) (StableSet, error) {
	rows, err := m.list(ctx, stickProduct)
	if err != nil {
		return StableSet{}, err
	}
	releases, _ := m.fromGitHub(stickProduct, rows)
	return selectStableSet(releases, installed)
}

func selectStableSet(releases []release, installed uint64) (StableSet, error) {
	var s StableSet
	for _, r := range releases {
		if !r.Preview && r.Asset && r.Epoch > installed && r.Epoch > s.Epoch {
			s = StableSet{Tag: r.Tag, Epoch: r.Epoch, Digests: map[string]string{}}
		}
	}
	if s.Epoch == 0 {
		return s, nil
	}
	for _, r := range releases {
		if r.Preview || !r.Asset || r.Epoch != s.Epoch {
			continue
		}
		if r.Tag != s.Tag || len(r.SHA256) != 32 || s.Digests[r.Kind] != "" {
			return StableSet{}, errRelease
		}
		s.Digests[r.Kind] = hex.EncodeToString(r.SHA256)
		s.files = append(s.files, r)
	}
	for _, board := range Boards {
		if s.Digests[board] == "" {
			return StableSet{}, errRelease
		}
	}
	return s, nil
}

func (m *Manager) StableFile(ctx context.Context, s StableSet, board string) ([]byte, uint64, string, error) {
	for i := range s.files {
		if s.files[i].Kind == board {
			return m.stableBytes(ctx, &s.files[i])
		}
	}
	return nil, 0, "", errRelease
}

func (m *Manager) stableBytes(ctx context.Context, best *release) ([]byte, uint64, string, error) {
	board := best.Kind
	data, epoch, e := m.StickPackage(board)
	if e != nil || epoch != best.Epoch || m.verify(best, data) != nil {
		f, e := os.CreateTemp(m.options.Dir, "pilot-*")
		if e != nil {
			return nil, 0, "", e
		}
		defer os.Remove(f.Name())
		defer f.Close()
		if e = m.overHTTP(ctx, stickProduct, best, f, false, func(int64) {}); e != nil {
			return nil, 0, "", e
		}
		data, e = os.ReadFile(f.Name())
		if e != nil {
			return nil, 0, "", e
		}
	}
	if err := m.verify(best, data); err != nil {
		return nil, 0, "", errors.Join(ErrPilotSignature, err)
	}
	hash := sha256.Sum256(data[12 : 12+binary.BigEndian.Uint32(data[8:12])])
	return data, best.Epoch, hex.EncodeToString(hash[:]), nil
}

var ErrPilotSignature = errors.New("stable application verification failed")
