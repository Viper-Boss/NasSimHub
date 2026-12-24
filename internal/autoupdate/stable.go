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
	if err = m.verify(best, data); err != nil {
		return nil, 0, "", errors.Join(ErrPilotSignature, err)
	}
	hash := sha256.Sum256(data[12 : 12+binary.BigEndian.Uint32(data[8:12])])
	return data, best.Epoch, hex.EncodeToString(hash[:]), nil
}

var ErrPilotSignature = errors.New("stable application verification failed")
