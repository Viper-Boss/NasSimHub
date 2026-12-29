// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/smsclass"
)

type AIRecord struct {
	Version, Day, Scheduled string
	Sealed, Report          []byte
	Used                    int
}

var errAIConflict = errors.New("assistant settings changed")

func (s *Store) AIRead(ctx context.Context, user string) (a AIRecord, err error) {
	if user == "" {
		err = s.database.QueryRowContext(ctx, "SELECT revision,sealed FROM ai_provider WHERE id=1").Scan(&a.Version, &a.Sealed)
	} else {
		err = s.database.QueryRowContext(ctx, "SELECT revision,sealed,quota_day,used,scheduled,report FROM ai_preferences WHERE owner=?", user).Scan(&a.Version, &a.Sealed, &a.Day, &a.Used, &a.Scheduled, &a.Report)
	}
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return
}

func aiChanged(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, e := result.RowsAffected(); e != nil || n != 1 {
		return errAIConflict
	}
	return nil
}

// Updating consent invalidates all saved reports. Usage survives a consent
// change to prevent resetting a provider's daily quota by toggling a line.
func (s *Store) AIWrite(ctx context.Context, user, old, next string, sealed []byte) error {
	if user == "" {
		if old == "" {
			return aiChanged(s.database.ExecContext(ctx, "INSERT OR IGNORE INTO ai_provider(id,revision,sealed) VALUES(1,?,?)", next, sealed))
		}
		return aiChanged(s.database.ExecContext(ctx, "UPDATE ai_provider SET revision=?,sealed=? WHERE id=1 AND revision=?", next, sealed, old))
	}
	if old == "" {
		return aiChanged(s.database.ExecContext(ctx, "INSERT OR IGNORE INTO ai_preferences(owner,revision,sealed) VALUES(?,?,?)", user, next, sealed))
	}
	return aiChanged(s.database.ExecContext(ctx, "UPDATE ai_preferences SET revision=?,sealed=?,scheduled='',report=NULL WHERE owner=? AND revision=?", next, sealed, user, old))
}

func (s *Store) AIReserve(ctx context.Context, user, rev, provider, day string, limit int) error {
	return aiChanged(s.database.ExecContext(ctx, `UPDATE ai_preferences SET used=CASE WHEN quota_day=? THEN used+1 ELSE 1 END,quota_day=?
 WHERE owner=? AND revision=? AND (quota_day!=? OR used<?) AND EXISTS (SELECT 1 FROM ai_provider WHERE id=1 AND revision=?)`, day, day, user, rev, day, limit, provider))
}
func (s *Store) AISaveReport(ctx context.Context, user, rev, day string, data []byte) error {
	return aiChanged(s.database.ExecContext(ctx, "UPDATE ai_preferences SET report=?,scheduled=? WHERE owner=? AND revision=? AND scheduled!=?", data, day, user, rev, day))
}
func (s *Store) AIReportUsers(ctx context.Context) ([]string, error) {
	rows, err := s.database.QueryContext(ctx, `SELECT a.owner FROM ai_preferences a JOIN modemdeck_users u ON u.id=a.owner WHERE u.enabled=1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

type AIStats struct {
	Line      string `json:"line"`
	Important int    `json:"important"`
	Missed    int    `json:"missed"`
	Notes     int    `json:"notes"`
}

// Read bodies locally for classification only. Count the full reporting window,
// independently of the short notice feed and without exposing numbers or text.
func (s *Store) AIReport(ctx context.Context, from, to time.Time) ([]AIStats, error) {
	p, ok := auth.PrincipalFromContext(ctx)
	if !ok {
		return nil, errAIConflict
	}
	out := []AIStats{}
	for _, line := range p.AllowedLineIDs {
		item := AIStats{Line: line}
		if p.Allows(line, auth.Calls) {
			err := s.database.QueryRowContext(ctx, `SELECT COUNT(*) FROM call_history ch WHERE `+missedCallFilter+` AND ch.line_id=? AND julianday(COALESCE(NULLIF(ch.ended_at,''),ch.created_at))>=julianday(?) AND julianday(COALESCE(NULLIF(ch.ended_at,''),ch.created_at))<julianday(?)`, line, from.UTC().Format(time.RFC3339Nano), to.UTC().Format(time.RFC3339Nano)).Scan(&item.Missed)
			if err != nil {
				return nil, err
			}
		}
		if p.Allows(line, auth.Recordings) {
			err := s.database.QueryRowContext(ctx, "SELECT COUNT(*) FROM sip_voicemail WHERE owner=? AND line_id=? AND created>=? AND created<? AND expires>?", p.UserID, line, from.UnixMilli(), to.UnixMilli(), time.Now().UnixMilli()).Scan(&item.Notes)
			if err != nil {
				return nil, err
			}
		}
		if !p.Allows(line, auth.SMS) {
			out = append(out, item)
			continue
		}
		rows, err := s.database.QueryContext(ctx, `SELECT content FROM sms WHERE type=1 AND deleted_at IS NULL AND line_id=? AND julianday(COALESCE(timestamp,created_at))>=julianday(?) AND julianday(COALESCE(timestamp,created_at))<julianday(?)`, line, from.UTC().Format(time.RFC3339Nano), to.UTC().Format(time.RFC3339Nano))
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var text string
			if err = rows.Scan(&text); err != nil {
				rows.Close()
				return nil, err
			}
			switch smsclass.Classify(text) {
			case smsclass.CategoryUrgent, smsclass.CategoryService:
				item.Important++
			}
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}
