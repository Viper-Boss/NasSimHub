// SPDX-License-Identifier: AGPL-3.0-only
package recording

import (
	"context"
	"os"

	"github.com/human-agent65535/modemdeck/internal/store"
)

// Reuse the recording root descriptor and no-follow file checks. No path
// comes from the browser. A replaced or edited file requires a new preview.
func (s *Service) InspectExpired(c store.ExpiredClip) (os.FileInfo, error) {
	if s == nil || !validOpaqueID(c.CallID) || !validOpaqueID(c.ID) {
		return nil, ErrInvalidArgument
	}
	file, err := s.files.open(c.CallID + "/" + c.ID + ".ogg")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	st, err := file.Stat()
	if err != nil || st.Size() != c.Bytes {
		return nil, ErrConflict
	}
	return st, nil
}

func (s *Service) RemoveExpired(ctx context.Context, c store.ExpiredClip, before int64, original os.FileInfo) error {
	repo, ok := s.repository.(interface {
		DeleteExpiredSegment(context.Context, store.ExpiredClip, int64) error
	})
	if !ok || original == nil {
		return ErrInvalidArgument
	}
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	st, err := s.InspectExpired(c)
	if err != nil || !os.SameFile(st, original) || !st.ModTime().Equal(original.ModTime()) {
		return ErrConflict
	}
	if err = repo.DeleteExpiredSegment(ctx, c, before); err != nil {
		return err
	}
	defer s.notifyChanged()
	return s.files.remove(c.CallID + "/" + c.ID + ".ogg")
}
