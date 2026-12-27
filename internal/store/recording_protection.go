// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/human-agent65535/modemdeck/internal/auth"
)

// Unlike personal favorites, removal protection is global to a segment.
// Administrative permission and line scope are both required for changes.
func (s *Store) SetRecordingProtection(ctx context.Context, items []RecordingIdentity, on bool) error {
	if p, ok := auth.PrincipalFromContext(ctx); ok && p.Role != auth.RoleAdmin {
		return ErrRecordingNotFound
	}
	return s.recordingLocks(ctx, items, &on)
}
func (s *Store) CheckRecordingDeletion(ctx context.Context, items []RecordingIdentity) error {
	return s.recordingLocks(ctx, items, nil)
}
func (s *Store) recordingLocks(ctx context.Context, items []RecordingIdentity, on *bool) error {
	if len(items) == 0 || len(items) > 100 {
		return ErrRecordingValidation
	}
	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, r := range items {
		var line, status string
		var protected bool
		err = tx.QueryRowContext(ctx, `SELECT c.line_id,r.status,EXISTS(SELECT 1 FROM recording_protection x WHERE x.segment=r.id)
   FROM modemdeck_call_recordings r JOIN call_history c ON r.call_id=c.id WHERE r.call_id=? AND r.id=?`, r.CallID, r.ID).Scan(&line, &status, &protected)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrRecordingNotFound
		}
		if err != nil {
			return err
		}
		if !principalCanAccessLine(ctx, line) {
			return ErrRecordingNotFound
		}
		if status == RecordingSegmentPending || status == RecordingSegmentRecording {
			return ErrRecordingInProgress
		}
		if on == nil {
			if protected {
				return ErrRecordingInProgress
			}
			continue
		}
		if *on {
			_, err = tx.ExecContext(ctx, `INSERT INTO recording_protection(segment) VALUES(?) ON CONFLICT(segment) DO NOTHING`, r.ID)
		} else {
			_, err = tx.ExecContext(ctx, `DELETE FROM recording_protection WHERE segment=?`, r.ID)
		}
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

// CallDeletionProtected checks the complete selection before the first file
// can be removed. DeleteCall also enforces the lock inside the actual DELETE,
// covering a protection change between this preview and the writer.
func (s *Store) CallDeletionProtected(ctx context.Context, ids []string) (bool, error) {
	if len(ids) == 0 || len(ids) > 100 {
		return false, ErrRecordingValidation
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return false, err
	}
	var protected bool
	err = s.database.QueryRowContext(ctx, `SELECT EXISTS(
      SELECT 1 FROM modemdeck_call_recordings r
      JOIN recording_protection p ON p.segment=r.id
      WHERE r.call_id IN(SELECT value FROM json_each(?)))`, string(raw)).Scan(&protected)
	return protected, err
}
