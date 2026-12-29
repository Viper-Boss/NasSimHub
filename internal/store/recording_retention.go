// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"time"

	"github.com/human-agent65535/modemdeck/internal/auth"
)

// The gateway health graph measures a real schema read, not an integrity scan.
func (s *Store) ProbeDatabase(ctx context.Context) error {
	var count int
	return s.database.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema").Scan(&count)
}

type ExpiredClip struct {
	CallID, ID, Line string
	Ended, Bytes     int64
}

const oldClips = ` FROM modemdeck_call_recordings r JOIN call_history c ON c.id=r.call_id
 WHERE r.status='ready' AND r.size_bytes>0 AND r.relative_path=r.call_id || '/' || r.id || '.ogg'
 AND c.phase IN ('ended','failed') AND unixepoch(c.ended_at) < ?
 AND unixepoch(r.ended_at) < ? AND unixepoch(r.ended_at)>0
 AND NOT EXISTS(SELECT 1 FROM modemdeck_call_recordings a WHERE a.call_id=c.id AND a.status IN ('recording','pending'))`

// Protect every user's favorites without exposing whose favorite it is.
const keepClip = `(c.is_favorite<>0
 OR EXISTS(SELECT 1 FROM recording_protection p WHERE p.segment=r.id)
 OR EXISTS(SELECT 1 FROM modemdeck_call_recording_state f WHERE f.call_id=c.id AND f.is_favorite<>0)
 OR EXISTS(SELECT 1 FROM modemdeck_user_recording_state f WHERE f.call_id=c.id AND f.is_favorite<>0)
 OR EXISTS(SELECT 1 FROM modemdeck_user_call_state f WHERE f.call_id=c.id AND f.is_favorite<>0))`

func (s *Store) ExpiredRecordings(ctx context.Context, before int64) ([]ExpiredClip, int, error) {
	p, ok := auth.PrincipalFromContext(ctx)
	if !ok || !p.IsAdmin() || before <= 0 || before > time.Now().Add(-24*time.Hour).Unix() {
		return nil, 0, ErrRecordingValidation
	}
	scope, args, _ := principalLineScope(ctx, "c.line_id")
	args = append([]any{before, before}, args...)
	base := oldClips + " AND " + scope
	var protected int
	if err := s.database.QueryRowContext(ctx, "SELECT count(*)"+base+" AND "+keepClip, args...).Scan(&protected); err != nil {
		return nil, 0, err
	}
	rows, e := s.database.QueryContext(ctx, "SELECT r.call_id,r.id,c.line_id,unixepoch(r.ended_at),r.size_bytes"+base+" AND NOT "+keepClip+" ORDER BY unixepoch(r.ended_at),r.id LIMIT 101", args...)
	if e != nil {
		return nil, 0, e
	}
	defer rows.Close()
	var result []ExpiredClip
	for rows.Next() {
		var c ExpiredClip
		if err := rows.Scan(&c.CallID, &c.ID, &c.Line, &c.Ended, &c.Bytes); err != nil {
			return nil, 0, err
		}
		result = append(result, c)
	}
	return result, protected, rows.Err()
}

// Match both authorization and all eligibility predicates in the DELETE.
// Neither a new favorite nor a changed recording can slip through the preview.
func (s *Store) DeleteExpiredSegment(ctx context.Context, c ExpiredClip, before int64) error {
	p, ok := auth.PrincipalFromContext(ctx)
	if !ok || !p.IsAdmin() || !p.CanAccessLine(c.Line) || before <= 0 || before > time.Now().Add(-24*time.Hour).Unix() {
		return ErrRecordingValidation
	}
	guard := " AND id IN (SELECT r.id" + oldClips + " AND NOT " + keepClip + " AND r.id=? AND c.line_id=? AND unixepoch(r.ended_at)=? AND r.size_bytes=?)"
	return s.removeRecordingSegment(ctx, c.CallID, c.ID, guard, before, before, c.ID, c.Line, c.Ended, c.Bytes)
}
