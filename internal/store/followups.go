// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/human-agent65535/modemdeck/internal/auth"
)

const FollowupPageSize = 32

var ErrFollowupInput = errors.New("invalid follow-up request")
var ErrFollowupChanged = errors.New("follow-up unavailable or changed")

// The opaque source ID and its personal revision are the only data the
// browser can send back to change state. Never trust a peer or owner from it.
type FollowupRef struct {
	Kind     string `json:"kind"`
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
}

type FollowupRequest struct {
	Action string        `json:"action"`
	Line   string        `json:"line_id"`
	Kind   string        `json:"kind"`
	Bucket string        `json:"bucket"`
	Search string        `json:"search"`
	Page   int           `json:"page"`
	Items  []FollowupRef `json:"items"`
	DueMS  int64         `json:"due_ms"`
}

type FollowupRow struct {
	FollowupRef
	Bucket      string `json:"bucket"`
	Line        string `json:"line_id"`
	Peer        string `json:"peer"`
	Contact     string `json:"contact"`
	TimestampMS int64  `json:"timestamp_ms"`
	Unread      int    `json:"unread"`
	DueMS       int64  `json:"due_ms"`
	ChangedMS   int64  `json:"changed_ms"`
}

type FollowupCount struct {
	Line   string `json:"line_id"`
	Kind   string `json:"kind"`
	Bucket string `json:"bucket"`
	Count  int    `json:"count"`
}

type FollowupResult struct {
	NowMS    int64           `json:"now_ms"`
	NextMS   int64           `json:"next_ms"`
	DueCount int             `json:"due_count"`
	LatestMS int64           `json:"latest_ms"`
	Counts   []FollowupCount `json:"counts"`
	Rows     []FollowupRow   `json:"rows"`
	Page     int             `json:"page"`
	Total    int             `json:"total"`
	Updated  int             `json:"updated"`
}

const endedCallSQL = `(ch.phase IN ('ended','failed') OR COALESCE(ch.ended_at,'')<>'')`
const failedSMSSQL = `m.type=2 AND m.delivery_status='failed'`
const followupViewerSQL = `WITH modemdeck_viewer(user_id,now_ms) AS (SELECT ?,?),`
const followupSourcesSQL = `sources(kind,id,line_id,peer,stamp,pending,saved_kind,done,due_ms,changed_ms,revision) AS (`
const followupTasksSQL = `
 ), classified AS (
  SELECT *, saved_kind IN ('missed','failed') AND saved_kind<>kind AS resolved FROM sources
 ), tasks AS (
  SELECT kind,id,line_id,peer,stamp,pending,revision,
    CASE WHEN resolved THEN 0 ELSE due_ms END AS due_ms,
    CASE WHEN resolved THEN 0 ELSE changed_ms END AS changed_ms,
    CASE WHEN resolved THEN 'open' WHEN done=1 THEN 'done'
         WHEN due_ms>(SELECT now_ms FROM modemdeck_viewer) THEN 'later' ELSE 'open' END AS bucket
  FROM classified
 ) `

// A detail view can schedule the exact record even after opening it marked
// it read. Reclassify it from live data on both inspection and the write.
func followupDetail(ctx context.Context, now int64, ref FollowupRef) (string, []any) {
	p, _ := auth.PrincipalFromContext(ctx)
	args := []any{p.UserID, now, ref.ID}
	var source string
	if ref.Kind == "call" || ref.Kind == "missed" {
		scope, lines, _ := principalLineScope(auth.ForPermission(ctx, auth.Calls), "ch.line_id")
		args = append(args, lines...)
		source = `
 SELECT CASE WHEN ` + missedCallFilter + ` THEN 'missed' ELSE 'call' END,
   ch.id,ch.line_id,ch.remote_number,COALESCE(ch.ended_at,ch.created_at),0,
   f.kind,f.done,f.due_ms,f.changed_ms,f.revision
 FROM call_history ch LEFT JOIN communication_followups f
   ON f.owner=` + viewerUserIDSQL + ` AND f.call_id=ch.id
 WHERE ch.id=? AND ` + endedCallSQL + ` AND ` + scope
	} else {
		scope, lines, _ := principalLineScope(auth.ForPermission(ctx, auth.SMS), "m.line_id")
		args = append(args, lines...)
		source = `
 SELECT CASE WHEN ` + failedSMSSQL + ` THEN 'failed' ELSE 'message' END,
   CAST(m.id AS TEXT),m.line_id,m.peer,COALESCE(m.timestamp,m.created_at),0,
   f.kind,f.done,f.due_ms,f.changed_ms,f.revision
 FROM sms m LEFT JOIN communication_followups f
   ON f.owner=` + viewerUserIDSQL + ` AND f.sms_id=m.id
 WHERE m.id=? AND m.type IN (1,2) AND m.deleted_at IS NULL AND ` + scope
	}
	return followupViewerSQL + followupSourcesSQL + source + followupTasksSQL, args
}

// Build the same source set for the counters, the current page and writes.
// Use the highest unread row ID, not the phone timestamp: a delayed SMS
// should create a new item even when the previous reminder was completed.
// The saved branch keeps a scheduled reminder after the source was read.
// No copies of phone numbers, SMS bodies or contact names are persisted here.
func followupSource(ctx context.Context, now int64, selected bool) (string, []any) {
	p, _ := auth.PrincipalFromContext(ctx)
	threads, threadArgs, _ := principalLineScope(auth.ForPermission(ctx, auth.SMS), "sc.line_id")
	sms, smsArgs, _ := principalLineScope(auth.ForPermission(ctx, auth.SMS), "m.line_id")
	calls, callArgs, _ := principalLineScope(auth.ForPermission(ctx, auth.Calls), "ch.line_id")
	manual := calls
	saved, failed := sms, sms
	if selected {
		// A write has at most one page of source IDs. Recheck the whole
		// conversation for a newer message, but don't hold SQLite's writer
		// lock while scanning unrelated conversations and call history.
		threads += ` AND (sc.line_id,sc.peer) IN (
			SELECT line_id,peer FROM sms WHERE id IN (SELECT id FROM chosen WHERE kind='message')
		)`
		saved += " AND f.sms_id IN (SELECT id FROM chosen WHERE kind='message')"
		failed += " AND m.id IN (SELECT id FROM chosen WHERE kind='failed')"
		calls += " AND ch.id IN (SELECT id FROM chosen WHERE kind='missed')"
		manual += " AND f.call_id IN (SELECT id FROM chosen WHERE kind='call')"
	}
	readCall := "COALESCE(cs.is_read,0)=1"
	if p.IsAdmin() {
		readCall += " OR (ch.endpoint_line_id LIKE 'nsh:rsh-%' AND COALESCE(ch.read_at,'')<>'')"
	}
	args := []any{p.UserID, now}
	args = append(args, threadArgs...)
	args = append(args, smsArgs...)
	args = append(args, smsArgs...)
	args = append(args, callArgs...)
	args = append(args, callArgs...)
	return followupViewerSQL + `
 pending_threads AS MATERIALIZED (
  SELECT COALESCE((
    SELECT MAX(unread_message.id) FROM sms unread_message
    WHERE unread_message.line_id=sc.line_id AND unread_message.peer=sc.peer
      AND ` + unreadMessageSQL(p) + `
  ), CASE WHEN user_state.marked_unread=1 THEN sc.last_sms_id END) AS sms_id,
   sc.line_id, sc.peer
  FROM sms_contacts sc
  LEFT JOIN modemdeck_user_message_thread_state user_state ON
    user_state.user_id=` + viewerUserIDSQL + ` AND user_state.line_id=sc.line_id AND user_state.peer=sc.peer
  WHERE ` + threads + `
 ),
 message_keys AS (
  SELECT sms_id,line_id,peer,1 AS pending FROM pending_threads WHERE sms_id IS NOT NULL
  UNION ALL
  SELECT f.sms_id,m.line_id,m.peer,0 FROM communication_followups f JOIN sms m ON m.id=f.sms_id
  WHERE f.owner=` + viewerUserIDSQL + ` AND f.sms_id IS NOT NULL AND f.kind='message' AND ` + saved + `
  AND f.sms_id NOT IN (SELECT sms_id FROM pending_threads WHERE sms_id IS NOT NULL)
 ),
 ` + followupSourcesSQL + `
  SELECT 'message', CAST(m.id AS TEXT), m.line_id,m.peer,COALESCE(m.timestamp,m.created_at),k.pending,
    f.kind,f.done,f.due_ms,f.changed_ms,f.revision
  FROM message_keys k JOIN sms m ON k.sms_id=m.id AND m.line_id=k.line_id AND m.peer=k.peer
  LEFT JOIN communication_followups f ON f.owner=` + viewerUserIDSQL + ` AND f.sms_id=m.id
  WHERE m.deleted_at IS NULL AND NOT (` + failedSMSSQL + `)
  UNION ALL
  SELECT 'failed',CAST(m.id AS TEXT),m.line_id,m.peer,COALESCE(m.timestamp,m.created_at),0,
    f.kind,f.done,f.due_ms,f.changed_ms,f.revision
  FROM sms m LEFT JOIN communication_followups f ON f.owner=` + viewerUserIDSQL + ` AND f.sms_id=m.id
  WHERE ` + failedSMSSQL + ` AND m.deleted_at IS NULL AND ` + failed + `
  UNION ALL
  SELECT 'missed',ch.id,ch.line_id,ch.remote_number,COALESCE(ch.ended_at,ch.created_at),0,
    f.kind,f.done,f.due_ms,f.changed_ms,f.revision
  FROM call_history ch
  LEFT JOIN modemdeck_user_call_state cs ON cs.user_id=` + viewerUserIDSQL + ` AND cs.call_id=ch.id
  LEFT JOIN communication_followups f ON f.owner=` + viewerUserIDSQL + ` AND f.call_id=ch.id
  WHERE ` + missedCallFilter + ` AND ` + calls + ` AND (f.revision IS NOT NULL OR NOT (` + readCall + `))
  UNION ALL
  SELECT 'call',ch.id,ch.line_id,ch.remote_number,COALESCE(ch.ended_at,ch.created_at),0,
    f.kind,f.done,f.due_ms,f.changed_ms,f.revision
  -- Keep the small set of manually scheduled calls first. SQLite otherwise
  -- visits the entire line's call history even when there are none.
  FROM communication_followups f CROSS JOIN call_history ch
  WHERE f.owner=` + viewerUserIDSQL + ` AND f.call_id IS NOT NULL AND f.kind='call'
    AND ch.id=f.call_id AND ` + manual + `
    AND ` + endedCallSQL + ` AND NOT (` + missedCallFilter + `)` + followupTasksSQL, args
}

func validFollowupKind(kind string) bool {
	return kind == "missed" || kind == "message" || kind == "failed" || kind == "call"
}

func validFollowupRef(ref FollowupRef) bool {
	if ref.Revision < 0 || !validFollowupKind(ref.Kind) || strings.TrimSpace(ref.ID) == "" || len(ref.ID) > 512 {
		return false
	}
	if ref.Kind == "message" || ref.Kind == "failed" {
		id, err := strconv.ParseInt(ref.ID, 10, 64)
		return err == nil && id > 0 && ref.ID == strconv.FormatInt(id, 10)
	}
	return true
}

func (s *Store) Followups(ctx context.Context, req FollowupRequest) (FollowupResult, error) {
	return s.followupsAt(ctx, req, time.Now())
}

func (s *Store) followupsAt(ctx context.Context, req FollowupRequest, now time.Time) (FollowupResult, error) {
	var empty FollowupResult
	p, ok := auth.PrincipalFromContext(ctx)
	if !ok || req.Line != "" && !p.CanAccessLine(req.Line) {
		return empty, ErrFollowupChanged
	}
	if req.Action != "list" && req.Action != "summary" && (req.Line != "" || req.Kind != "" || req.Search != "" || req.Page != 0 || req.Bucket != "") {
		return empty, ErrFollowupInput
	}
	switch req.Action {
	case "clock":
		if req.DueMS != 0 || len(req.Items) != 0 {
			return empty, ErrFollowupInput
		}
		return s.followupClock(ctx, p, now.UnixMilli())
	case "inspect":
		if req.DueMS != 0 || len(req.Items) != 1 || !validFollowupRef(req.Items[0]) || (req.Items[0].Kind != "message" && req.Items[0].Kind != "call") {
			return empty, ErrFollowupInput
		}
	case "done", "restore", "later", "schedule":
		return s.updateFollowups(ctx, req, now)
	case "list", "summary":
		if len(req.Items) != 0 || req.DueMS != 0 || req.Page < 0 || req.Page > 1_000_000 || utf8.RuneCountInString(req.Search) > 80 || (req.Kind != "" && !validFollowupKind(req.Kind)) {
			return empty, ErrFollowupInput
		}
		if req.Bucket == "" {
			req.Bucket = "open"
		}
		if req.Bucket != "open" && req.Bucket != "later" && req.Bucket != "done" {
			return empty, ErrFollowupInput
		}
	default:
		return empty, ErrFollowupInput
	}
	out := FollowupResult{NowMS: now.UnixMilli(), Counts: []FollowupCount{}, Rows: []FollowupRow{}}
	tx, err := s.database.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return empty, err
	}
	defer tx.Rollback()
	if req.Action == "inspect" {
		source, args := followupDetail(ctx, out.NowMS, req.Items[0])
		out.Total = 1
		if err := readFollowupPage(ctx, tx, source, args, req, &out); err != nil {
			return empty, err
		}
		if len(out.Rows) != 1 {
			return empty, ErrFollowupChanged
		}
		return out, tx.Commit()
	}
	source, args := followupSource(ctx, out.NowMS, false)
	rows, err := tx.QueryContext(ctx, source+`SELECT line_id,kind,bucket,COUNT(*),COALESCE(MIN(due_ms),0)
 FROM tasks GROUP BY line_id,kind,bucket ORDER BY line_id,kind,bucket`, args...)
	if err != nil {
		return empty, fmt.Errorf("count follow-ups: %w", err)
	}
	for rows.Next() {
		var c FollowupCount
		var due int64
		if err := rows.Scan(&c.Line, &c.Kind, &c.Bucket, &c.Count, &due); err != nil {
			rows.Close()
			return empty, err
		}
		if c.Bucket == "later" && (out.NextMS == 0 || due < out.NextMS) {
			out.NextMS = due
		}
		out.Counts = append(out.Counts, c)
		if c.Bucket == req.Bucket && (req.Line == "" || req.Line == c.Line) && (req.Kind == "" || req.Kind == c.Kind) {
			out.Total += c.Count
		}
	}
	if err := rows.Err(); err != nil {
		return empty, err
	}
	if req.Action == "list" && out.Total > 0 {
		if err := readFollowupPage(ctx, tx, source, args, req, &out); err != nil {
			return empty, err
		}
	}
	return out, tx.Commit()
}

// A visible web session can check reminders without reading the user's
// communication history. Even counts must follow current line grants and
// deletions, not the grants in effect when the reminder was scheduled.
func (s *Store) followupClock(ctx context.Context, p auth.Principal, now int64) (FollowupResult, error) {
	out := FollowupResult{NowMS: now}
	sms, lines, _ := principalLineScope(auth.ForPermission(ctx, auth.SMS), "m.line_id")
	calls, other, _ := principalLineScope(auth.ForPermission(ctx, auth.Calls), "ch.line_id")
	scope := "((" + sms + ") OR (" + calls + "))"
	lines = append(lines, other...)
	args := append([]any{now, now, now, p.UserID}, lines...)
	err := s.database.QueryRowContext(ctx, `SELECT COUNT(*) FILTER (WHERE f.due_ms<=?),
		COALESCE(MAX(f.due_ms) FILTER (WHERE f.due_ms<=?),0),
		COALESCE(MIN(f.due_ms) FILTER (WHERE f.due_ms>?),0)
		FROM communication_followups f
		LEFT JOIN sms m ON m.id=f.sms_id
		LEFT JOIN call_history ch ON ch.id=f.call_id
		WHERE f.owner=? AND f.done=0 AND f.due_ms>0 AND `+scope+`
		AND `+validReminderSource, args...).Scan(&out.DueCount, &out.LatestMS, &out.NextMS)
	return out, err
}

func readFollowupPage(ctx context.Context, tx *sql.Tx, source string, args []any, req FollowupRequest, out *FollowupResult) error {
	contact := fmt.Sprintf(contactNameForNumberSQL, "t.peer", contactOwnerSQL(ctx, "contacts"))
	filter := ""
	if req.Action != "inspect" {
		filter = " WHERE t.bucket=?"
		args = append(args, req.Bucket)
	}
	if req.Line != "" {
		filter += " AND t.line_id=?"
		args = append(args, req.Line)
	}
	if req.Kind != "" {
		filter += " AND t.kind=?"
		args = append(args, req.Kind)
	}
	if q := strings.TrimSpace(req.Search); q != "" {
		pattern := searchPattern(q)
		filter += ` AND (LOWER(t.peer) LIKE ? ESCAPE '\' OR LOWER(` + contact + `) LIKE ? ESCAPE '\')`
		args = append(args, pattern, pattern)
		if err := tx.QueryRowContext(ctx, source+"SELECT COUNT(*) FROM tasks t"+filter, args...).Scan(&out.Total); err != nil {
			return err
		}
	}
	if out.Total == 0 {
		return nil
	}
	out.Page = min(req.Page, (out.Total-1)/FollowupPageSize)
	// Due reminders come first. Use the row ID as a stable tie-breaker when
	// several devices report a call or SMS at the same instant.
	order := "COALESCE(t.due_ms,0) DESC, event_ms DESC"
	if req.Bucket == "later" {
		order = "t.due_ms ASC"
	} else if req.Bucket == "done" {
		order = "t.changed_ms DESC"
	}
	// Counters and writes only need the latest unread ID. Count individual
	// messages only for the visible page, never for older saved reminders.
	p, _ := auth.PrincipalFromContext(ctx)
	order += ", t.kind,t.id DESC"
	stmt := source + `, page AS (
 SELECT t.*, COALESCE(CAST(ROUND(unixepoch(t.stamp,'subsec')*1000) AS INTEGER),0) AS event_ms
 FROM tasks t` + filter + " ORDER BY " + order + ` LIMIT ? OFFSET ?
 )
 SELECT t.kind,t.id,t.line_id,t.peer,` + contact + `,t.event_ms,
 CASE WHEN t.pending=1 THEN (
   SELECT COUNT(*) FROM sms unread_message
   WHERE unread_message.line_id=t.line_id AND unread_message.peer=t.peer AND ` + unreadMessageSQL(p) + `
 ) ELSE 0 END,
 COALESCE(t.due_ms,0),COALESCE(t.changed_ms,0),COALESCE(t.revision,0),t.bucket
 FROM page t LEFT JOIN modemdeck_user_message_thread_state user_state ON
   t.pending=1 AND user_state.user_id=` + viewerUserIDSQL + `
   AND user_state.line_id=t.line_id AND user_state.peer=t.peer
 ORDER BY ` + order
	args = append(args, FollowupPageSize, out.Page*FollowupPageSize)
	rows, err := tx.QueryContext(ctx, stmt, args...)
	if err != nil {
		return fmt.Errorf("list follow-ups: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var r FollowupRow
		if err := rows.Scan(&r.Kind, &r.ID, &r.Line, &r.Peer, &r.Contact, &r.TimestampMS, &r.Unread, &r.DueMS, &r.ChangedMS, &r.Revision, &r.Bucket); err != nil {
			return err
		}
		out.Rows = append(out.Rows, r)
	}
	return rows.Err()
}

func (s *Store) updateFollowups(ctx context.Context, req FollowupRequest, now time.Time) (FollowupResult, error) {
	var empty FollowupResult
	if len(req.Items) < 1 || len(req.Items) > FollowupPageSize || req.Action == "schedule" && len(req.Items) != 1 {
		return empty, ErrFollowupInput
	}
	if req.Action == "later" || req.Action == "schedule" {
		if req.DueMS <= now.UnixMilli() || req.DueMS > now.Add(31*24*time.Hour).UnixMilli() {
			return empty, ErrFollowupInput
		}
	} else if req.DueMS != 0 {
		return empty, ErrFollowupInput
	}
	var source string
	var args []any
	if req.Action == "schedule" {
		source, args = followupDetail(ctx, now.UnixMilli(), req.Items[0])
	} else {
		source, args = followupSource(ctx, now.UnixMilli(), true)
	}
	refs := make([]string, 0, len(req.Items))
	seen := map[[2]string]bool{}
	for _, item := range req.Items {
		key := [2]string{item.Kind, item.ID}
		if !validFollowupRef(item) || seen[key] {
			return empty, ErrFollowupInput
		}
		seen[key] = true
		refs = append(refs, "(?,?,?)")
		args = append(args, item.Kind, item.ID, item.Revision)
	}
	args = append(args, req.Action == "done", req.DueMS, now.UnixMilli())
	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return empty, err
	}
	defer tx.Rollback()
	// Start with a write to avoid upgrading a deferred WAL reader. Evaluate
	// permissions and revisions inside that same statement. A single stale,
	// deleted or inaccessible row rolls back the whole selection.
	stmt := source + `, chosen(kind,id,rev) AS (VALUES ` + strings.Join(refs, ",") + `)
 INSERT INTO communication_followups(owner,kind,sms_id,call_id,done,due_ms,changed_ms,revision)
 SELECT ` + viewerUserIDSQL + `,t.kind,
 CASE WHEN t.kind IN ('message','failed') THEN CAST(t.id AS INTEGER) END,
 CASE WHEN t.kind IN ('call','missed') THEN t.id END,?,?,?,1
 FROM tasks t JOIN chosen r ON r.kind=t.kind AND r.id=t.id AND r.rev=COALESCE(t.revision,0)
 WHERE true
 ON CONFLICT DO UPDATE SET kind=excluded.kind,done=excluded.done,due_ms=excluded.due_ms,changed_ms=excluded.changed_ms,revision=communication_followups.revision+1`
	result, err := tx.ExecContext(ctx, stmt, args...)
	if err != nil {
		return empty, fmt.Errorf("save follow-ups: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return empty, err
	}
	if int(count) != len(req.Items) {
		return empty, ErrFollowupChanged
	}
	if err := tx.Commit(); err != nil {
		return empty, err
	}
	return FollowupResult{NowMS: now.UnixMilli(), Updated: int(count)}, nil
}
