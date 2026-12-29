// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/human-agent65535/modemdeck/internal/auth"
)

// DailyItem omits hardware identity and transport metadata. Only search returns
// message text. The activity overview never needs bodies or phone numbers.
type DailyItem struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Line   string `json:"line,omitempty"`
	Title  string `json:"title,omitempty"`
	Detail string `json:"detail,omitempty"`
	At     int64  `json:"at,omitempty"`
	Token  string `json:"token,omitempty"`
	Read   bool   `json:"read,omitempty"`
}

func (s *Store) DailyCommunications(ctx context.Context, action, term string) ([]DailyItem, error) {
	p, ok := auth.PrincipalFromContext(ctx)
	if !ok {
		return nil, errors.New("account required")
	}
	out := []DailyItem{}
	if action == "search" {
		contacts, err := s.Contacts(ctx, ContactQuery{Search: term, Limit: 5})
		if err != nil {
			return nil, err
		}
		for _, c := range contacts {
			item := DailyItem{Kind: "contact", ID: c.ID, Title: c.DisplayName}
			for _, ph := range c.Phones {
				if ph.Primary || item.Detail == "" {
					item.Detail = ph.OriginalNumber
				}
			}
			out = append(out, item)
		}
		calls, err := s.Calls(auth.ForPermission(ctx, auth.Calls), CallQuery{Search: term, Limit: 5})
		if err != nil {
			return nil, err
		}
		for _, c := range calls {
			out = append(out, DailyItem{Kind: "call", ID: c.ID, Line: c.LineID, Title: c.RemoteNumber, Detail: c.ContactName})
		}
	}
	if len(p.AllowedLineIDs) == 0 {
		return out, nil
	}
	sms, args, _ := principalLineScope(auth.ForPermission(ctx, auth.SMS), "m.line_id")
	calls, ca, _ := principalLineScope(auth.ForPermission(ctx, auth.Calls), "ch.line_id")
	const smsAt = `CAST(COALESCE((julianday(COALESCE(m.timestamp,m.created_at))-2440587.5)*86400000,0) AS INTEGER)`
	const callAt = `CAST(COALESCE((julianday(COALESCE(NULLIF(ch.ended_at,''),ch.created_at))-2440587.5)*86400000,0) AS INTEGER)`
	var query string
	switch action {
	case "search":
		// Match any retained SMS, even if a later message has replaced its preview.
		query = `SELECT 'sms',CAST(m.id AS TEXT),m.line_id,m.peer,
   substr(m.content, max(1,instr(lower(m.content),lower(?))-24),100),` + smsAt + `
   FROM sms m WHERE m.deleted_at IS NULL AND ` + sms + `
   AND (instr(lower(m.content),lower(?))>0 OR instr(m.peer,?)>0 OR EXISTS (
    SELECT 1 FROM contact_phones phone JOIN contacts c ON c.id=phone.contact_id
    WHERE phone.canonical_e164=m.peer AND c.owner_user_id=? AND instr(lower(c.display_name),lower(?))>0))
   ORDER BY m.id DESC LIMIT 6`
		args = append(append([]any{term}, args...), term, term, p.UserID, term)
	case "notices":
		notes, err := s.VoiceNotes(auth.ForPermission(ctx, auth.Recordings))
		if err != nil {
			return nil, err
		}
		for _, n := range notes[:min(60, len(notes))] {
			out = append(out, DailyItem{Kind: "voicemail", ID: n.ID, Line: n.Line, At: n.Created})
		}
		query = `SELECT * FROM (SELECT 'sms',CAST(m.id AS TEXT),m.line_id,m.peer,'',` + smsAt + ` AS stamp FROM sms m
   WHERE m.deleted_at IS NULL AND m.type=1 AND ` + sms + ` ORDER BY m.id DESC LIMIT 60)
   UNION ALL SELECT * FROM (SELECT 'missed',ch.id,ch.line_id,ch.remote_number,'',` + callAt + ` AS stamp
   FROM call_history ch WHERE ` + missedCallFilter + ` AND ` + calls + ` ORDER BY ch.ended_at DESC LIMIT 60)`
		args = append(args, ca...)
	case "activity":
		query = `SELECT 'sms','',m.line_id,'','',MAX(` + smsAt + `) FROM sms m WHERE m.deleted_at IS NULL AND ` + sms + ` GROUP BY m.line_id
  UNION ALL SELECT 'call','',ch.line_id,'','',MAX(` + callAt + `) FROM call_history ch WHERE ` + calls + ` GROUP BY ch.line_id`
		args = append(args, ca...)
	default:
		return nil, errors.New("unknown feed")
	}
	rows, err := s.database.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item DailyItem
		if err = rows.Scan(&item.Kind, &item.ID, &item.Line, &item.Title, &item.Detail, &item.At); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// Only recordings still associated with a visible call can supply a transcript.
func (s *Store) DailyRecordingLines(ctx context.Context, ids []string) (map[string]string, error) {
	result := make(map[string]string)
	scope, args, ok := principalLineScope(auth.ForPermission(ctx, auth.Recordings), "ch.line_id")
	if !ok || len(ids) == 0 {
		return result, nil
	}
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := s.database.QueryContext(ctx, `SELECT r.id,ch.line_id FROM call_history ch JOIN modemdeck_call_recordings r ON r.call_id=ch.id WHERE `+scope+` AND r.id IN (`+placeholders(len(ids))+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, line string
		if err := rows.Scan(&id, &line); err != nil {
			return nil, err
		}
		result[id] = line
	}
	return result, rows.Err()
}

// Read state is private to the web account. It never acknowledges the source
// SMS or missed call. No copy of a contact or communication is stored.
func (s *Store) DailyReads(ctx context.Context, mark []string) (map[string]bool, error) {
	p, ok := auth.PrincipalFromContext(ctx)
	if !ok || len(mark) > 200 {
		return nil, errors.New("invalid notice scope")
	}
	if len(mark) > 0 {
		parts := make([]string, 0, len(mark))
		args := make([]any, 0, len(mark)*3)
		now := time.Now().UnixMilli()
		for _, token := range mark {
			parts = append(parts, "(?,?,?)")
			args = append(args, p.UserID, token, now)
		}
		tx, err := s.database.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO communication_notice_reads(owner,token,seen) VALUES `+strings.Join(parts, ","), args...); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM communication_notice_reads WHERE owner=? AND token NOT IN
   (SELECT token FROM communication_notice_reads WHERE owner=? ORDER BY seen DESC,token LIMIT 4096)`, p.UserID, p.UserID); err != nil {
			return nil, err
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
	}
	rows, err := s.database.QueryContext(ctx, `SELECT token FROM communication_notice_reads WHERE owner=?`, p.UserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string]bool)
	for rows.Next() {
		var token string
		if err = rows.Scan(&token); err != nil {
			return nil, err
		}
		result[token] = true
	}
	return result, rows.Err()
}
