// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"time"
)

const NotificationReminder = "followup_due"

// The foreground clock, scheduler and retries must agree when a failed SMS
// is delivered or a previously missed call is subsequently reconciled.
const validReminderSource = `((m.id IS NOT NULL AND m.deleted_at IS NULL AND
    (f.kind='message' OR (` + failedSMSSQL + `)))
    OR (f.kind='call' AND ` + endedCallSQL + `)
    OR (f.kind='missed' AND ` + missedCallFilter + `))`

// Read-only while idle. A saved reminder survives reading the original message.
// Never backfill stale notifications after a long outage: older tasks stay on the board.
const dueReminders = `
 FROM communication_followups f
 LEFT JOIN sms m ON f.sms_id=m.id AND m.deleted_at IS NULL
 LEFT JOIN call_history ch ON f.call_id=ch.id
 JOIN modemdeck_user_lines l ON l.user_id=f.owner AND l.line_id=COALESCE(m.line_id,ch.line_id)
 AND (l.permissions & CASE WHEN f.sms_id IS NOT NULL THEN 1 ELSE 2 END) != 0
 JOIN modemdeck_users u ON u.id=f.owner AND u.enabled=1
 WHERE f.done=0 AND f.due_ms>0 AND f.due_ms>? AND f.due_ms<=?
 AND ` + validReminderSource + `
 AND NOT EXISTS(SELECT 1 FROM communication_reminder_events e
   WHERE e.owner=f.owner AND (e.sms_id=f.sms_id OR e.call_id=f.call_id))
 AND EXISTS(SELECT 1 FROM modemdeck_web_push_subscriptions s JOIN modemdeck_auth_sessions a
   ON a.session_token_digest=s.session_token_digest WHERE a.user_id=f.owner)`

type dueTask struct {
	owner, line   string
	sms           sql.NullInt64
	call          sql.NullString
	due, revision int64
}

func (s *Store) QueueDueReminders(ctx context.Context, now time.Time) error {
	const lifetime = 24 * time.Hour
	start, end := now.Add(-lifetime).UnixMilli(), now.UnixMilli()
	rows, err := s.database.QueryContext(ctx, `SELECT f.owner,l.line_id,f.sms_id,f.call_id,f.due_ms,f.revision`+dueReminders+` ORDER BY f.due_ms LIMIT 64`, start, end)
	if err != nil {
		return err
	}
	defer rows.Close()
	var batch []dueTask
	for rows.Next() {
		var task dueTask
		if err := rows.Scan(&task.owner, &task.line, &task.sms, &task.call, &task.due, &task.revision); err != nil {
			return err
		}
		batch = append(batch, task)
	}
	if err := rows.Err(); err != nil || len(batch) == 0 {
		return err
	}
	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, task := range batch {
		// Revalidate after taking the SQLite writer lock. Two workers or a concurrent
		// reschedule cannot enqueue the same reminder twice.
		key := "followup-" + rand.Text()
		due := time.UnixMilli(task.due).UTC()
		result, err := tx.ExecContext(ctx, `INSERT INTO modemdeck_notification_events
   (event_key,event_type,resource_id,line_id,occurred_at)
   SELECT ?,?,'',l.line_id,?`+dueReminders+`
   AND f.owner=? AND l.line_id=? AND f.sms_id IS ? AND f.call_id IS ? AND f.due_ms=? AND f.revision=?`,
			key, NotificationReminder, databaseTime(due), start, end, task.owner, task.line, task.sms, task.call, task.due, task.revision)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			continue
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO communication_reminder_events(event_key,owner,sms_id,call_id)
   VALUES (?,?,?,?)`, key, task.owner, task.sms, task.call); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO modemdeck_web_push_deliveries(event_key,subscription_id,next_attempt_at,expires_at)
   SELECT ?,s.id,?,? FROM modemdeck_web_push_subscriptions s JOIN modemdeck_auth_sessions a
   ON a.session_token_digest=s.session_token_digest WHERE a.user_id=?`, key, databaseTime(due), databaseTime(due.Add(lifetime)), task.owner); err != nil {
			return err
		}
	}
	return tx.Commit()
}
