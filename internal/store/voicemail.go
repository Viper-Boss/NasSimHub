// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/human-agent65535/modemdeck/internal/auth"
)

const NotificationVoicemail = "sip_voicemail"

var ErrMailboxChanged = errors.New("mailbox unavailable or changed")

// The recipient is snapshotted for each message. Reassigning a mailbox
// cannot give another member access to earlier recordings.
type Mailbox struct {
	Line     string `json:"line"`
	Owner    string `json:"owner"`
	Enabled  bool   `json:"enabled"`
	Days     int    `json:"days"`
	Revision string `json:"revision"`
}

type VoiceNote struct {
	ID      string `json:"id"`
	Line    string `json:"line"`
	Created int64  `json:"created"`
	Expires int64  `json:"expires"`
}

func (s *Store) Mailboxes(ctx context.Context) ([]Mailbox, error) {
	p, ok := auth.PrincipalFromContext(ctx)
	if !ok || !p.IsAdmin() {
		return nil, ErrMailboxChanged
	}
	rows, err := s.database.QueryContext(ctx, `SELECT line_id,owner,enabled,days,revision FROM sip_mailboxes`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Mailbox{}
	for rows.Next() {
		var x Mailbox
		if err := rows.Scan(&x.Line, &x.Owner, &x.Enabled, &x.Days, &x.Revision); err != nil {
			return nil, err
		}
		if slices.Contains(p.AllowedLineIDs, x.Line) {
			items = append(items, x)
		}
	}
	return items, rows.Err()
}

func (s *Store) ConfigureMailbox(ctx context.Context, m Mailbox) error {
	p, ok := auth.PrincipalFromContext(ctx)
	if !ok || !p.IsAdmin() || !slices.Contains(p.AllowedLineIDs, m.Line) || m.Days < 1 || m.Days > 30 {
		return ErrMailboxChanged
	}
	result, err := s.database.ExecContext(ctx, `INSERT INTO sip_mailboxes(line_id,owner,enabled,days,revision)
 SELECT l.line_id,u.id,?,?,? FROM modemdeck_user_lines l JOIN modemdeck_users u ON u.id=l.user_id
 WHERE l.line_id=? AND u.id=? AND u.enabled=1 AND (l.permissions & 4)!=0
 AND (?='' OR EXISTS (SELECT 1 FROM sip_mailboxes WHERE line_id=l.line_id AND revision=?))
 ON CONFLICT(line_id) DO UPDATE SET owner=excluded.owner,enabled=excluded.enabled,days=excluded.days,
 revision=excluded.revision
 WHERE sip_mailboxes.revision=?`, m.Enabled, m.Days, rand.Text(), m.Line, m.Owner, m.Revision, m.Revision, m.Revision)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return ErrMailboxChanged
	}
	return nil
}

// Check the recipient's live grant and storage bounds both before answering
// and when committing. Leave existing messages untouched when at capacity.
const canRecordMailbox = ` FROM sip_mailboxes b
 JOIN modemdeck_user_lines l ON l.line_id=b.line_id AND l.user_id=b.owner
 AND (l.permissions & 4)!=0
 JOIN modemdeck_users u ON u.id=b.owner AND u.enabled=1
 WHERE b.enabled=1 AND b.line_id=?
 AND (SELECT COUNT(*) FROM sip_voicemail WHERE line_id=b.line_id)<30
 AND (SELECT COUNT(*) FROM sip_voicemail)<120
 AND (SELECT COALESCE(SUM(length(samples)),0) FROM sip_voicemail)<120000000`

func (s *Store) ActiveMailbox(ctx context.Context, line string) (string, error) {
	var rev string
	err := s.database.QueryRowContext(ctx, `SELECT IFNULL((SELECT b.revision`+canRecordMailbox+`),'') FROM sip_mailboxes WHERE line_id=? AND enabled=1`, line, line).Scan(&rev)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if rev == "" && err == nil {
		return "", ErrMailboxChanged
	}
	return rev, err
}

func (s *Store) SaveVoiceNote(ctx context.Context, line, revision, id string, samples []byte) error {
	if id == "" || len(samples) < 1 || len(samples) > 15728640 {
		return ErrMailboxChanged
	}
	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UTC()
	key := "voicemail-" + id
	result, err := tx.ExecContext(ctx, `INSERT INTO sip_voicemail(id,line_id,owner,created,expires,samples)
 SELECT ?,b.line_id,b.owner,?,?+86400000*b.days,?`+canRecordMailbox+` AND b.revision=?`, id, now.UnixMilli(), now.UnixMilli(), samples, line, revision)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return ErrMailboxChanged
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO modemdeck_notification_events(event_key,event_type,resource_id,line_id,occurred_at)
 VALUES(?,?,?,?,?)`, key, NotificationVoicemail, id, line, databaseTime(now)); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO modemdeck_web_push_deliveries(event_key,subscription_id,next_attempt_at,expires_at)
 SELECT ?,s.id,?,? FROM modemdeck_web_push_subscriptions s JOIN modemdeck_auth_sessions a
 ON a.session_token_digest=s.session_token_digest JOIN sip_voicemail v ON v.owner=a.user_id AND v.id=?`,
		key, databaseTime(now), databaseTime(now.Add(webPushLifetime)), id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ExpireVoiceNotes(ctx context.Context, now time.Time) error {
	var due bool
	if err := s.database.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sip_voicemail WHERE expires<=?)`, now.UnixMilli()).Scan(&due); err != nil || !due {
		return err
	}
	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `DELETE FROM modemdeck_notification_events WHERE event_key IN
 (SELECT 'voicemail-'||id FROM sip_voicemail WHERE expires<=?)`, now.UnixMilli()); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM sip_voicemail WHERE expires<=?`, now.UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}

const visibleNote = ` FROM sip_voicemail v JOIN modemdeck_user_lines l ON v.owner=l.user_id AND v.line_id=l.line_id
 AND (l.permissions & 4)!=0
 JOIN modemdeck_users u ON u.id=v.owner AND u.enabled=1 WHERE v.owner=? AND v.expires>? AND `

func (s *Store) VoiceNotes(ctx context.Context) ([]VoiceNote, error) {
	p, ok := auth.PrincipalFromContext(ctx)
	if !ok {
		return nil, ErrMailboxChanged
	}
	scope, args, ok := principalLineScope(ctx, "v.line_id")
	items := []VoiceNote{}
	if !ok {
		return items, nil
	}
	rows, err := s.database.QueryContext(ctx, `SELECT v.id,v.line_id,v.created,v.expires`+visibleNote+scope+` ORDER BY v.created DESC LIMIT 256`, append([]any{p.UserID, time.Now().UnixMilli()}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var x VoiceNote
		if err := rows.Scan(&x.ID, &x.Line, &x.Created, &x.Expires); err != nil {
			return nil, err
		}
		items = append(items, x)
	}
	return items, rows.Err()
}

func (s *Store) ReadVoiceNote(ctx context.Context, id string, remove bool) ([]byte, error) {
	p, ok := auth.PrincipalFromContext(ctx)
	if !ok {
		return nil, ErrMailboxChanged
	}
	scope, args, ok := principalLineScope(ctx, "v.line_id")
	if !ok {
		return nil, ErrMailboxChanged
	}
	args = append([]any{p.UserID, time.Now().UnixMilli(), id}, args...)
	where := visibleNote + "v.id=? AND " + scope
	if !remove {
		var data []byte
		err := s.database.QueryRowContext(ctx, "SELECT v.samples"+where, args...).Scan(&data)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrMailboxChanged
		}
		return data, err
	}
	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, "DELETE FROM sip_voicemail WHERE id IN (SELECT v.id"+where+")", args...)
	if err != nil {
		return nil, err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return nil, ErrMailboxChanged
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM modemdeck_notification_events WHERE event_key=?", "voicemail-"+id); err != nil {
		return nil, err
	}
	return nil, tx.Commit()
}
