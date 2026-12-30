package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/human-agent65535/modemdeck/internal/auth"
)

// A notification nobody could be shown for a day is history, not news.
const webPushLifetime = 24 * time.Hour

var ErrWebPushSessionEnded = errors.New("the browser session has ended")

type WebPushIdentity struct {
	PublicKey  string
	Nonce      []byte
	Ciphertext []byte
}

type WebPushSubscription struct {
	ID            string
	SessionDigest auth.SessionTokenDigest
	Endpoint      string
	P256DH        string
	AuthSecret    string
	ShowContent   bool
	Language      string
	// Local hours during which notifications arrive without sound.
	// Equal values mean no quiet hours.
	QuietFrom int
	QuietTo   int
	TimeZone  string
}

type WebPushDelivery struct {
	Subscription      WebPushSubscription
	EventKey          string
	EventType         string
	ResourceID        string
	LineID            string
	LineLabel         string
	Peer              string
	ContactName       string
	Body              string
	EndpointLineID    string
	EndpointMessageID string
	OccurredAt        time.Time
	ExpiresAt         time.Time
	AttemptCount      int
	SessionCreatedAt  time.Time
	SessionLastSeenAt time.Time
	// Eligible: the account is enabled and may still use this line.
	Eligible bool
	// Unseen: the message or call still exists and this user has not opened it.
	Unseen bool
}

func (s *Store) WebPushIdentity(ctx context.Context) (WebPushIdentity, bool, error) {
	var identity WebPushIdentity
	err := s.database.QueryRowContext(ctx, `
		SELECT public_key, private_key_nonce, private_key_ciphertext
		FROM modemdeck_web_push_identity WHERE singleton = 1`,
	).Scan(&identity.PublicKey, &identity.Nonce, &identity.Ciphertext)
	if errors.Is(err, sql.ErrNoRows) {
		return WebPushIdentity{}, false, nil
	}
	if err != nil {
		return WebPushIdentity{}, false, fmt.Errorf("read Web Push identity: %w", err)
	}
	return identity, true, nil
}

// ReplaceWebPushIdentity also forgets every subscription: a browser binds its
// subscription to the key it was given, so none of them works with a new one.
func (s *Store) ReplaceWebPushIdentity(ctx context.Context, identity WebPushIdentity) error {
	transaction, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin Web Push identity change: %w", err)
	}
	defer transaction.Rollback()
	if _, err := transaction.ExecContext(ctx, `DELETE FROM modemdeck_web_push_subscriptions`); err != nil {
		return fmt.Errorf("clear Web Push subscriptions: %w", err)
	}
	if _, err := transaction.ExecContext(ctx, `
		INSERT OR REPLACE INTO modemdeck_web_push_identity (
			singleton, public_key, private_key_nonce, private_key_ciphertext
		) VALUES (1, ?, ?, ?)`,
		identity.PublicKey, identity.Nonce, identity.Ciphertext,
	); err != nil {
		return fmt.Errorf("store Web Push identity: %w", err)
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("commit Web Push identity: %w", err)
	}
	return nil
}

const webPushSubscriptionColumns = `subscription.id, subscription.session_token_digest,
	subscription.endpoint, subscription.p256dh, subscription.auth_secret,
	subscription.show_content, subscription.language,
	subscription.quiet_from, subscription.quiet_to, subscription.time_zone`

func (subscription *WebPushSubscription) targets(digest *[]byte) []any {
	return []any{
		&subscription.ID, digest,
		&subscription.Endpoint, &subscription.P256DH, &subscription.AuthSecret,
		&subscription.ShowContent, &subscription.Language,
		&subscription.QuietFrom, &subscription.QuietTo, &subscription.TimeZone,
	}
}

func (s *Store) WebPushSubscription(
	ctx context.Context,
	session auth.SessionTokenDigest,
) (WebPushSubscription, bool, error) {
	var subscription WebPushSubscription
	var digest []byte
	err := s.database.QueryRowContext(ctx,
		`SELECT `+webPushSubscriptionColumns+`
		 FROM modemdeck_web_push_subscriptions subscription
		 WHERE subscription.session_token_digest = ?`,
		session[:],
	).Scan(subscription.targets(&digest)...)
	if errors.Is(err, sql.ErrNoRows) {
		return WebPushSubscription{}, false, nil
	}
	if err != nil {
		return WebPushSubscription{}, false, fmt.Errorf("read Web Push subscription: %w", err)
	}
	copy(subscription.SessionDigest[:], digest)
	return subscription, true, nil
}

// SaveWebPushSubscription keeps at most one subscription per browser session.
// An endpoint belongs to one browser, so whoever is signed in there now owns
// it: the previous account must not keep receiving on that screen.
func (s *Store) SaveWebPushSubscription(ctx context.Context, subscription WebPushSubscription) error {
	if subscription.ID == "" || subscription.Endpoint == "" ||
		subscription.P256DH == "" || subscription.AuthSecret == "" {
		return errors.New("save Web Push subscription: identity is incomplete")
	}
	transaction, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin Web Push subscription: %w", err)
	}
	defer transaction.Rollback()
	var sessions int
	if err := transaction.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM modemdeck_auth_sessions WHERE session_token_digest = ?`,
		subscription.SessionDigest[:],
	).Scan(&sessions); err != nil {
		return fmt.Errorf("read Web Push session: %w", err)
	}
	if sessions == 0 {
		return ErrWebPushSessionEnded
	}
	if _, err := transaction.ExecContext(ctx, `
		DELETE FROM modemdeck_web_push_subscriptions
		WHERE (session_token_digest = ? OR endpoint = ?)
			AND NOT (session_token_digest = ? AND endpoint = ?)`,
		subscription.SessionDigest[:], subscription.Endpoint,
		subscription.SessionDigest[:], subscription.Endpoint,
	); err != nil {
		return fmt.Errorf("replace Web Push subscription: %w", err)
	}
	if _, err := transaction.ExecContext(ctx, `
		INSERT INTO modemdeck_web_push_subscriptions (
			id, session_token_digest, endpoint, p256dh, auth_secret,
			show_content, language, quiet_from, quiet_to, time_zone
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(endpoint) DO UPDATE SET
			p256dh = excluded.p256dh, auth_secret = excluded.auth_secret,
			show_content = excluded.show_content, language = excluded.language,
			quiet_from = excluded.quiet_from, quiet_to = excluded.quiet_to,
			time_zone = excluded.time_zone, updated_at = CURRENT_TIMESTAMP`,
		subscription.ID, subscription.SessionDigest[:], subscription.Endpoint,
		subscription.P256DH, subscription.AuthSecret, subscription.ShowContent,
		subscription.Language, subscription.QuietFrom, subscription.QuietTo,
		subscription.TimeZone,
	); err != nil {
		return fmt.Errorf("store Web Push subscription: %w", err)
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("commit Web Push subscription: %w", err)
	}
	return nil
}

func (s *Store) DeleteWebPushSubscription(ctx context.Context, session auth.SessionTokenDigest) error {
	if _, err := s.database.ExecContext(ctx,
		`DELETE FROM modemdeck_web_push_subscriptions WHERE session_token_digest = ?`,
		session[:],
	); err != nil {
		return fmt.Errorf("delete Web Push subscription: %w", err)
	}
	return nil
}

// ForgetWebPushEndpoint drops a subscription its push service says is gone.
// The endpoint is compared too, so a browser that has just renewed keeps its
// new subscription.
func (s *Store) ForgetWebPushEndpoint(ctx context.Context, id, endpoint string) error {
	if _, err := s.database.ExecContext(ctx,
		`DELETE FROM modemdeck_web_push_subscriptions WHERE id = ? AND endpoint = ?`,
		id, endpoint,
	); err != nil {
		return fmt.Errorf("forget Web Push endpoint: %w", err)
	}
	return nil
}

// WebPushAudience is every browser an enabled administrator is signed in on.
func (s *Store) WebPushAudience(ctx context.Context) ([]WebPushDelivery, error) {
	rows, err := s.database.QueryContext(ctx, `
		SELECT `+webPushSubscriptionColumns+`, session.created_at_unix, session.last_seen_at_unix
		FROM modemdeck_web_push_subscriptions subscription
		JOIN modemdeck_auth_sessions session
			ON session.session_token_digest = subscription.session_token_digest
		JOIN modemdeck_users user ON user.id = session.user_id
		WHERE user.enabled = 1 AND user.role = 'admin'`)
	if err != nil {
		return nil, fmt.Errorf("query Web Push audience: %w", err)
	}
	defer rows.Close()
	audience := make([]WebPushDelivery, 0)
	for rows.Next() {
		var member WebPushDelivery
		var digest []byte
		var createdAt, lastSeenAt int64
		if err := rows.Scan(append(member.Subscription.targets(&digest), &createdAt, &lastSeenAt)...); err != nil {
			return nil, fmt.Errorf("scan Web Push audience: %w", err)
		}
		copy(member.Subscription.SessionDigest[:], digest)
		member.SessionCreatedAt = time.Unix(createdAt, 0).UTC()
		member.SessionLastSeenAt = time.Unix(lastSeenAt, 0).UTC()
		audience = append(audience, member)
	}
	return audience, rowsError("read Web Push audience", rows.Err())
}

func enqueueWebPush(
	ctx context.Context,
	transaction *sql.Tx,
	eventKey, eventType, lineID string,
	occurredAt time.Time,
) error {
	if eventType != NotificationIncomingSMS && eventType != NotificationMissedCall {
		return nil
	}
	// A network whose clock runs ahead must not delay the notification.
	if now := time.Now(); occurredAt.After(now) {
		occurredAt = now
	}
	if _, err := transaction.ExecContext(ctx, `
		INSERT OR IGNORE INTO modemdeck_web_push_deliveries (
			event_key, subscription_id, status, next_attempt_at, expires_at
		)
		SELECT ?, subscription.id, ?, ?, ?
		FROM modemdeck_web_push_subscriptions subscription
		JOIN modemdeck_auth_sessions session
			ON session.session_token_digest = subscription.session_token_digest
		JOIN modemdeck_users user ON user.id = session.user_id AND user.enabled = 1
		JOIN modemdeck_user_lines access
			ON access.user_id = user.id AND access.line_id = ?
			AND (access.permissions & CASE WHEN ?='incoming_sms' THEN 1 ELSE 2 END)!=0`,
		eventKey, NotificationPending,
		databaseTime(occurredAt), databaseTime(occurredAt.Add(webPushLifetime)),
		lineID, eventType,
	); err != nil {
		return fmt.Errorf("allocate Web Push deliveries: %w", err)
	}
	return nil
}

func (s *Store) PendingWebPushDeliveries(
	ctx context.Context,
	now time.Time,
	limit int,
) ([]WebPushDelivery, error) {
	return s.webPushRows(ctx, `delivery.status = ? AND julianday(delivery.next_attempt_at) <= julianday(?)`,
		boundedLimit(limit), NotificationPending, databaseTime(now))
}

// ClaimedWebPushDelivery re-reads both the grant and the source after waiting
// for a worker. A queued snapshot must never authorize the eventual send.
func (s *Store) ClaimedWebPushDelivery(ctx context.Context, key, sub, token string) (WebPushDelivery, error) {
	rows, err := s.webPushRows(ctx, `delivery.status=? AND delivery.event_key=? AND delivery.subscription_id=? AND delivery.attempt_token=?`,
		1, NotificationSending, key, sub, token)
	if err != nil || len(rows) == 0 {
		return WebPushDelivery{}, err
	}
	d := rows[0]
	d.AttemptCount-- // claim increments this counter before the current attempt
	return d, nil
}

func (s *Store) webPushRows(ctx context.Context, condition string, limit int, args ...any) ([]WebPushDelivery, error) {
	rows, err := s.database.QueryContext(ctx, `
		SELECT `+webPushSubscriptionColumns+`,
			delivery.event_key, event.event_type, event.resource_id, event.line_id,
			COALESCE(NULLIF(line.line_label, ''), line.phone_number, ''), event.peer,
			COALESCE((
				SELECT MAX(contact.display_name)
				FROM contact_phones phone
				JOIN contacts contact ON contact.id = phone.contact_id
				WHERE phone.canonical_e164 = event.peer
					AND contact.owner_user_id = user.id
				GROUP BY phone.canonical_e164
				HAVING COUNT(DISTINCT contact.id) = 1
			), ''),
			event.body, COALESCE(message.endpoint_line_id, ''),
			COALESCE(message.endpoint_message_id, ''),
			event.occurred_at, delivery.expires_at, delivery.attempt_count,
			session.created_at_unix, session.last_seen_at_unix,
			CASE WHEN user.enabled = 1 AND EXISTS (
				SELECT 1 FROM modemdeck_user_lines access
				WHERE access.user_id = user.id AND access.line_id = event.line_id
				  AND (access.permissions & CASE event.event_type WHEN 'incoming_sms' THEN 1 WHEN 'sip_voicemail' THEN 4
				   WHEN 'followup_due' THEN CASE WHEN EXISTS(SELECT 1 FROM communication_reminder_events re WHERE re.event_key=event.event_key AND re.sms_id IS NOT NULL) THEN 1 ELSE 2 END
				   ELSE 2 END)!=0
			) THEN 1 ELSE 0 END,
			CASE event.event_type
				WHEN 'sip_voicemail' THEN EXISTS (
				  SELECT 1 FROM sip_voicemail v WHERE v.id=event.resource_id
				   AND v.owner=user.id AND v.line_id=event.line_id AND v.expires>unixepoch()*1000
				)
				WHEN 'followup_due' THEN EXISTS (
					SELECT 1 FROM communication_reminder_events reminder
					JOIN communication_followups f ON f.owner=reminder.owner
					  AND f.sms_id IS reminder.sms_id AND f.call_id IS reminder.call_id
					LEFT JOIN sms m ON m.id=f.sms_id
					LEFT JOIN call_history ch ON ch.id=f.call_id
					WHERE reminder.event_key=event.event_key AND reminder.owner=user.id
					  AND f.done=0 AND COALESCE(m.line_id,ch.line_id)=event.line_id AND `+validReminderSource+`
				)
				WHEN 'incoming_sms' THEN message.id IS NOT NULL
					AND message.deleted_at IS NULL
					AND message.id > COALESCE((
						SELECT state.last_read_sms_id
						FROM modemdeck_user_message_thread_state state
						WHERE state.user_id = user.id AND state.line_id = message.line_id
							AND state.peer = message.peer
					), 0)
					AND NOT (user.role = 'admin' AND EXISTS (
						SELECT 1 FROM rustsimhub_sms_reads receipt WHERE receipt.sms_id = message.id
					))
				ELSE EXISTS (
					SELECT 1 FROM call_history call
					WHERE call.id = event.resource_id
						AND NOT EXISTS (
							SELECT 1 FROM modemdeck_user_call_state state
							WHERE state.user_id = user.id AND state.call_id = call.id
								AND state.is_read = 1
						)
						AND NOT (user.role = 'admin' AND call.read_at IS NOT NULL
							AND call.endpoint_line_id LIKE 'nsh:rsh-%')
				)
			END
		FROM modemdeck_web_push_deliveries delivery
		JOIN modemdeck_notification_events event ON event.event_key = delivery.event_key
		JOIN modemdeck_web_push_subscriptions subscription
			ON subscription.id = delivery.subscription_id
		JOIN modemdeck_auth_sessions session
			ON session.session_token_digest = subscription.session_token_digest
		JOIN modemdeck_users user ON user.id = session.user_id
		LEFT JOIN modemdeck_lines line ON line.line_id = event.line_id
		LEFT JOIN sms message ON event.event_type = 'incoming_sms'
			AND message.id = CAST(event.resource_id AS INTEGER)
		WHERE `+condition+`
		ORDER BY delivery.created_at, delivery.event_key, delivery.subscription_id
		LIMIT ?`,
		append(args, limit)...,
	)
	if err != nil {
		return nil, fmt.Errorf("query pending Web Push deliveries: %w", err)
	}
	defer rows.Close()
	deliveries := make([]WebPushDelivery, 0)
	for rows.Next() {
		var delivery WebPushDelivery
		var digest []byte
		var occurredAt, expiresAt string
		var createdAt, lastSeenAt int64
		targets := append(delivery.Subscription.targets(&digest),
			&delivery.EventKey, &delivery.EventType, &delivery.ResourceID, &delivery.LineID,
			&delivery.LineLabel, &delivery.Peer, &delivery.ContactName,
			&delivery.Body, &delivery.EndpointLineID, &delivery.EndpointMessageID,
			&occurredAt, &expiresAt, &delivery.AttemptCount,
			&createdAt, &lastSeenAt, &delivery.Eligible, &delivery.Unseen,
		)
		if err := rows.Scan(targets...); err != nil {
			return nil, fmt.Errorf("scan pending Web Push delivery: %w", err)
		}
		copy(delivery.Subscription.SessionDigest[:], digest)
		if delivery.OccurredAt, err = time.Parse(time.RFC3339Nano, occurredAt); err != nil {
			return nil, fmt.Errorf("parse Web Push occurrence: %w", err)
		}
		if delivery.ExpiresAt, err = time.Parse(time.RFC3339Nano, expiresAt); err != nil {
			return nil, fmt.Errorf("parse Web Push expiry: %w", err)
		}
		delivery.SessionCreatedAt = time.Unix(createdAt, 0).UTC()
		delivery.SessionLastSeenAt = time.Unix(lastSeenAt, 0).UTC()
		deliveries = append(deliveries, delivery)
	}
	return deliveries, rowsError("read pending Web Push deliveries", rows.Err())
}

func (s *Store) NextWebPushAttempt(ctx context.Context) (time.Time, bool, error) {
	var raw sql.NullString
	if err := s.database.QueryRowContext(ctx,
		`SELECT MIN(next_attempt_at) FROM modemdeck_web_push_deliveries WHERE status = ?`,
		NotificationPending,
	).Scan(&raw); err != nil {
		return time.Time{}, false, fmt.Errorf("query next Web Push attempt: %w", err)
	}
	if !raw.Valid || strings.TrimSpace(raw.String) == "" {
		return time.Time{}, false, nil
	}
	next, err := time.Parse(time.RFC3339Nano, raw.String)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("parse next Web Push attempt: %w", err)
	}
	return next.UTC(), true, nil
}

// RequeueSendingWebPushes retries what a restart interrupted. The browser
// replaces a notification with the same tag, so a repeat is not shown twice.
func (s *Store) RequeueSendingWebPushes(ctx context.Context, now time.Time) error {
	if _, err := s.database.ExecContext(ctx, `
		UPDATE modemdeck_web_push_deliveries
		SET status = ?, attempt_token = '', next_attempt_at = ?,
			last_error_class = 'process_interrupted', updated_at = CURRENT_TIMESTAMP
		WHERE status = ?`,
		NotificationPending, databaseTime(now), NotificationSending,
	); err != nil {
		return fmt.Errorf("requeue interrupted Web Pushes: %w", err)
	}
	return nil
}

func (s *Store) ClaimWebPushDelivery(
	ctx context.Context,
	eventKey, subscriptionID, attemptToken string,
) (bool, error) {
	if eventKey == "" || subscriptionID == "" || attemptToken == "" {
		return false, errors.New("claim Web Push: delivery identity is incomplete")
	}
	result, err := s.database.ExecContext(ctx, `
		UPDATE modemdeck_web_push_deliveries
		SET status = ?, attempt_token = ?, attempt_count = attempt_count + 1,
			last_error_class = '', updated_at = CURRENT_TIMESTAMP
		WHERE event_key = ? AND subscription_id = ? AND status = ?`,
		NotificationSending, attemptToken, eventKey, subscriptionID, NotificationPending,
	)
	if err != nil {
		return false, fmt.Errorf("claim Web Push: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("read Web Push claim count: %w", err)
	}
	return affected == 1, nil
}

// FinishWebPushDelivery records a result. The row may already be gone because
// the browser signed out while its message was in flight; that is not an error.
func (s *Store) FinishWebPushDelivery(
	ctx context.Context,
	eventKey, subscriptionID, attemptToken, status, errorClass string,
	nextAttempt time.Time,
) error {
	switch status {
	case NotificationAccepted, NotificationFailed, NotificationCancelled, NotificationExpired:
	case NotificationPending:
		if nextAttempt.IsZero() {
			return errors.New("finish Web Push: pending delivery requires a next attempt")
		}
	default:
		return fmt.Errorf("finish Web Push: invalid status %q", status)
	}
	if _, err := s.database.ExecContext(ctx, `
		UPDATE modemdeck_web_push_deliveries
		SET status = ?, attempt_token = '', last_error_class = ?,
			next_attempt_at = CASE WHEN ? = 'pending' THEN ? ELSE next_attempt_at END,
			updated_at = CURRENT_TIMESTAMP
		WHERE event_key = ? AND subscription_id = ? AND status = ? AND attempt_token = ?`,
		status, errorClass, status, databaseTime(nextAttempt),
		eventKey, subscriptionID, NotificationSending, attemptToken,
	); err != nil {
		return fmt.Errorf("finish Web Push: %w", err)
	}
	return nil
}
