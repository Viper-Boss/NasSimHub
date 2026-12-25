package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// A message the other NAS could not take for a week is no longer sent.
	directLifetime = 7 * 24 * time.Hour
	// directHistory bounds the received messages kept, across all peers.
	directHistory = 5000
)

var ErrDirectPeerNotFound = errors.New("the paired NAS does not exist")

type DirectSettings struct {
	Enabled            bool
	Name               string
	ListenPort         uint16
	Relay              bool
	IdentityNonce      []byte
	IdentityCiphertext []byte
}

type DirectPeer struct {
	ID          string
	Name        string
	Certificate []byte
	ExchangeKey []byte
	NKNAddress  string
	ShareSMS    bool
	ShareCalls  bool
	LineIDs     []string
	// Ended: the other side has removed this pairing.
	Ended      bool
	CreatedAt  time.Time
	LastSeenAt time.Time
	Waiting    int
}

type DirectDelivery struct {
	EventKey          string
	EventType         string
	LineLabel         string
	Sender            string
	Body              string
	EndpointLineID    string
	EndpointMessageID string
	OccurredAt        time.Time
	ExpiresAt         time.Time
	AttemptCount      int
	// Eligible: this line is still shared and the message still exists.
	Eligible bool
}

type DirectMessage struct {
	PeerID     string
	MessageID  string
	PeerName   string
	Kind       string
	LineLabel  string
	Sender     string
	Body       string
	OccurredAt time.Time
	ReceivedAt time.Time
	Read       bool
}

func (s *Store) DirectSettings(ctx context.Context) (DirectSettings, bool, error) {
	var settings DirectSettings
	err := s.database.QueryRowContext(ctx, `
		SELECT enabled, name, listen_port, relay_enabled, identity_nonce, identity_ciphertext
		FROM modemdeck_direct_settings WHERE singleton = 1`,
	).Scan(&settings.Enabled, &settings.Name, &settings.ListenPort, &settings.Relay,
		&settings.IdentityNonce, &settings.IdentityCiphertext)
	if errors.Is(err, sql.ErrNoRows) {
		return DirectSettings{}, false, nil
	}
	if err != nil {
		return DirectSettings{}, false, fmt.Errorf("read direct connection settings: %w", err)
	}
	return settings, true, nil
}

// ReplaceDirectIdentity also forgets every peer: each of them pinned the old
// identity and would refuse the new one.
func (s *Store) ReplaceDirectIdentity(ctx context.Context, settings DirectSettings) error {
	return s.direct(ctx, "replace direct identity", func(transaction *sql.Tx) error {
		if _, err := transaction.ExecContext(ctx, `DELETE FROM modemdeck_direct_peers`); err != nil {
			return err
		}
		_, err := transaction.ExecContext(ctx, `
			INSERT OR REPLACE INTO modemdeck_direct_settings (
				singleton, enabled, name, listen_port, relay_enabled, identity_nonce, identity_ciphertext
			) VALUES (1, ?, ?, ?, ?, ?, ?)`,
			settings.Enabled, settings.Name, settings.ListenPort, settings.Relay,
			settings.IdentityNonce, settings.IdentityCiphertext)
		return err
	})
}

func (s *Store) SaveDirectSettings(ctx context.Context, settings DirectSettings) error {
	return s.direct(ctx, "save direct connection settings", func(transaction *sql.Tx) error {
		_, err := transaction.ExecContext(ctx, `
			UPDATE modemdeck_direct_settings
			SET enabled = ?, name = ?, listen_port = ?, relay_enabled = ? WHERE singleton = 1`,
			settings.Enabled, settings.Name, settings.ListenPort, settings.Relay)
		return err
	})
}

func (s *Store) direct(ctx context.Context, action string, change func(*sql.Tx) error) error {
	transaction, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%s: %w", action, err)
	}
	defer transaction.Rollback()
	if err := change(transaction); err != nil {
		return fmt.Errorf("%s: %w", action, err)
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("%s: %w", action, err)
	}
	return nil
}

func (s *Store) DirectPeers(ctx context.Context) ([]DirectPeer, error) {
	rows, err := s.database.QueryContext(ctx, `
		SELECT peer.id, peer.name, peer.certificate, peer.exchange_key, peer.nkn_address,
			peer.share_sms, peer.share_calls, peer.ended, peer.created_at_unix, peer.last_seen_at_unix,
			(SELECT COUNT(*) FROM modemdeck_direct_deliveries delivery
				WHERE delivery.peer_id = peer.id AND delivery.status = 'pending'),
			COALESCE((SELECT GROUP_CONCAT(line.line_id, char(10)) FROM modemdeck_direct_peer_lines line
				WHERE line.peer_id = peer.id), '')
		FROM modemdeck_direct_peers peer ORDER BY peer.created_at_unix, peer.id`)
	if err != nil {
		return nil, fmt.Errorf("query direct peers: %w", err)
	}
	defer rows.Close()
	peers := make([]DirectPeer, 0)
	for rows.Next() {
		var peer DirectPeer
		var created, seen int64
		var lines string
		if err := rows.Scan(&peer.ID, &peer.Name, &peer.Certificate, &peer.ExchangeKey, &peer.NKNAddress,
			&peer.ShareSMS, &peer.ShareCalls, &peer.Ended, &created, &seen, &peer.Waiting, &lines); err != nil {
			return nil, fmt.Errorf("scan direct peer: %w", err)
		}
		peer.CreatedAt = time.Unix(created, 0).UTC()
		if seen > 0 {
			peer.LastSeenAt = time.Unix(seen, 0).UTC()
		}
		peer.LineIDs = make([]string, 0)
		if lines != "" {
			peer.LineIDs = strings.Split(lines, "\n")
		}
		peers = append(peers, peer)
	}
	return peers, rowsError("read direct peers", rows.Err())
}

// AddDirectPeer stores a pairing. Pairing again with the same NAS revives the
// old row and keeps what the administrator chose to share.
func (s *Store) AddDirectPeer(ctx context.Context, peer DirectPeer) error {
	if peer.ID == "" || len(peer.Certificate) == 0 || len(peer.ExchangeKey) == 0 {
		return errors.New("add direct peer: identity is incomplete")
	}
	return s.direct(ctx, "add direct peer", func(transaction *sql.Tx) error {
		_, err := transaction.ExecContext(ctx, `
			INSERT INTO modemdeck_direct_peers (
				id, name, certificate, exchange_key, nkn_address, created_at_unix
			) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET ended = 0, nkn_address = excluded.nkn_address,
				created_at_unix = excluded.created_at_unix`,
			peer.ID, peer.Name, peer.Certificate, peer.ExchangeKey, peer.NKNAddress, peer.CreatedAt.Unix())
		return err
	})
}

// SaveDirectPeer changes the name and what is shared.
func (s *Store) SaveDirectPeer(ctx context.Context, peer DirectPeer) error {
	return s.direct(ctx, "save direct peer", func(transaction *sql.Tx) error {
		result, err := transaction.ExecContext(ctx, `
			UPDATE modemdeck_direct_peers SET name = ?, share_sms = ?, share_calls = ? WHERE id = ?`,
			peer.Name, peer.ShareSMS, peer.ShareCalls, peer.ID)
		if err != nil {
			return err
		}
		if changed, err := result.RowsAffected(); err != nil || changed == 0 {
			return errors.Join(err, ErrDirectPeerNotFound)
		}
		if _, err := transaction.ExecContext(ctx,
			`DELETE FROM modemdeck_direct_peer_lines WHERE peer_id = ?`, peer.ID); err != nil {
			return err
		}
		for _, line := range peer.LineIDs {
			// A line that has disappeared meanwhile is simply not shared.
			if _, err := transaction.ExecContext(ctx, `
				INSERT OR IGNORE INTO modemdeck_direct_peer_lines (peer_id, line_id)
				SELECT ?, line_id FROM modemdeck_lines WHERE line_id = ?`, peer.ID, line); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) DeleteDirectPeer(ctx context.Context, id string) error {
	return s.direct(ctx, "delete direct peer", func(transaction *sql.Tx) error {
		result, err := transaction.ExecContext(ctx, `DELETE FROM modemdeck_direct_peers WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if removed, err := result.RowsAffected(); err != nil || removed == 0 {
			return errors.Join(err, ErrDirectPeerNotFound)
		}
		return nil
	})
}

func (s *Store) EndDirectPeer(ctx context.Context, id string) error {
	return s.direct(ctx, "end direct peer", func(transaction *sql.Tx) error {
		if _, err := transaction.ExecContext(ctx,
			`UPDATE modemdeck_direct_peers SET ended = 1 WHERE id = ?`, id); err != nil {
			return err
		}
		_, err := transaction.ExecContext(ctx, `
			UPDATE modemdeck_direct_deliveries SET status = 'cancelled', detail = 'unpaired'
			WHERE peer_id = ? AND status = 'pending'`, id)
		return err
	})
}

// TouchDirectPeer records contact; an empty address keeps the known one.
func (s *Store) TouchDirectPeer(ctx context.Context, id, nknAddress string, at time.Time) error {
	if _, err := s.database.ExecContext(ctx, `
		UPDATE modemdeck_direct_peers SET last_seen_at_unix = MAX(last_seen_at_unix, ?),
			nkn_address = CASE WHEN ? = '' THEN nkn_address ELSE ? END
		WHERE id = ?`, at.Unix(), nknAddress, nknAddress, id); err != nil {
		return fmt.Errorf("record direct peer contact: %w", err)
	}
	return nil
}

func enqueueDirect(
	ctx context.Context,
	transaction *sql.Tx,
	eventKey, eventType, lineID string,
	occurredAt time.Time,
) error {
	column := ""
	switch eventType {
	case NotificationIncomingSMS:
		column = "share_sms"
	case NotificationMissedCall:
		column = "share_calls"
	default:
		return nil
	}
	if now := time.Now(); occurredAt.After(now) {
		occurredAt = now
	}
	if _, err := transaction.ExecContext(ctx, `
		INSERT OR IGNORE INTO modemdeck_direct_deliveries (event_key, peer_id, next_attempt_at, expires_at)
		SELECT ?, peer.id, ?, ? FROM modemdeck_direct_peers peer
		JOIN modemdeck_direct_peer_lines line ON line.peer_id = peer.id AND line.line_id = ?
		WHERE peer.ended = 0 AND peer.`+column+` = 1`,
		eventKey, databaseTime(occurredAt), databaseTime(occurredAt.Add(directLifetime)), lineID,
	); err != nil {
		return fmt.Errorf("allocate direct deliveries: %w", err)
	}
	return nil
}

func (s *Store) PendingDirectDeliveries(
	ctx context.Context,
	peerID string,
	now time.Time,
	limit int,
) ([]DirectDelivery, error) {
	rows, err := s.database.QueryContext(ctx, `
		SELECT delivery.event_key, event.event_type,
			COALESCE(NULLIF(line.line_label, ''), line.phone_number, ''),
			event.peer, event.body,
			COALESCE(message.endpoint_line_id, ''), COALESCE(message.endpoint_message_id, ''),
			event.occurred_at, delivery.expires_at, delivery.attempt_count,
			EXISTS (SELECT 1 FROM modemdeck_direct_peer_lines shared
				WHERE shared.peer_id = peer.id AND shared.line_id = event.line_id)
			AND CASE event.event_type
				WHEN 'incoming_sms' THEN peer.share_sms = 1
					AND message.id IS NOT NULL AND message.deleted_at IS NULL
				ELSE peer.share_calls = 1
					AND EXISTS (SELECT 1 FROM call_history call WHERE call.id = event.resource_id)
			END
		FROM modemdeck_direct_deliveries delivery
		JOIN modemdeck_direct_peers peer ON peer.id = delivery.peer_id
		JOIN modemdeck_notification_events event ON event.event_key = delivery.event_key
		LEFT JOIN modemdeck_lines line ON line.line_id = event.line_id
		LEFT JOIN sms message ON event.event_type = 'incoming_sms'
			AND message.id = CAST(event.resource_id AS INTEGER)
		WHERE delivery.peer_id = ? AND delivery.status = 'pending'
			AND julianday(delivery.next_attempt_at) <= julianday(?)
		ORDER BY event.occurred_at, delivery.event_key LIMIT ?`,
		peerID, databaseTime(now), boundedLimit(limit))
	if err != nil {
		return nil, fmt.Errorf("query direct deliveries: %w", err)
	}
	defer rows.Close()
	deliveries := make([]DirectDelivery, 0)
	for rows.Next() {
		var delivery DirectDelivery
		var occurredAt, expiresAt string
		if err := rows.Scan(&delivery.EventKey, &delivery.EventType, &delivery.LineLabel,
			&delivery.Sender, &delivery.Body, &delivery.EndpointLineID, &delivery.EndpointMessageID,
			&occurredAt, &expiresAt, &delivery.AttemptCount, &delivery.Eligible); err != nil {
			return nil, fmt.Errorf("scan direct delivery: %w", err)
		}
		if delivery.OccurredAt, err = time.Parse(time.RFC3339Nano, occurredAt); err != nil {
			return nil, fmt.Errorf("parse direct delivery occurrence: %w", err)
		}
		if delivery.ExpiresAt, err = time.Parse(time.RFC3339Nano, expiresAt); err != nil {
			return nil, fmt.Errorf("parse direct delivery expiry: %w", err)
		}
		deliveries = append(deliveries, delivery)
	}
	return deliveries, rowsError("read direct deliveries", rows.Err())
}

// FinishDirectDelivery records an attempt. Detail holds the path that worked
// or the class of the failure, never message content.
func (s *Store) FinishDirectDelivery(
	ctx context.Context,
	eventKey, peerID, status, detail string,
	nextAttempt time.Time,
) error {
	switch status {
	case NotificationAccepted, NotificationFailed, NotificationCancelled, NotificationExpired:
	case NotificationPending:
		if nextAttempt.IsZero() {
			return errors.New("finish direct delivery: a pending delivery requires a next attempt")
		}
	default:
		return fmt.Errorf("finish direct delivery: invalid status %q", status)
	}
	if _, err := s.database.ExecContext(ctx, `
		UPDATE modemdeck_direct_deliveries
		SET status = ?, detail = ?, attempt_count = attempt_count + 1,
			next_attempt_at = CASE WHEN ? = 'pending' THEN ? ELSE next_attempt_at END
		WHERE event_key = ? AND peer_id = ? AND status = 'pending'`,
		status, detail, status, databaseTime(nextAttempt), eventKey, peerID); err != nil {
		return fmt.Errorf("finish direct delivery: %w", err)
	}
	return nil
}

// HastenDirectDeliveries retries now, because the peer can be reached again.
func (s *Store) HastenDirectDeliveries(ctx context.Context, peerID string, now time.Time) error {
	if _, err := s.database.ExecContext(ctx, `
		UPDATE modemdeck_direct_deliveries SET next_attempt_at = ?
		WHERE peer_id = ? AND status = 'pending'`, databaseTime(now), peerID); err != nil {
		return fmt.Errorf("hasten direct deliveries: %w", err)
	}
	return nil
}

// SaveDirectMessage reports false when this message was already received, also
// if it has been deleted here since.
func (s *Store) SaveDirectMessage(ctx context.Context, message DirectMessage) (bool, error) {
	added := false
	err := s.direct(ctx, "save direct message", func(transaction *sql.Tx) error {
		result, err := transaction.ExecContext(ctx, `
			INSERT OR IGNORE INTO modemdeck_direct_messages (
				peer_id, message_id, peer_name, kind, line_label, sender, body,
				occurred_at_unix, received_at_unix
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			message.PeerID, message.MessageID, message.PeerName, message.Kind, message.LineLabel,
			message.Sender, message.Body, message.OccurredAt.Unix(), message.ReceivedAt.Unix())
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		added = count == 1
		_, err = transaction.ExecContext(ctx, `
			DELETE FROM modemdeck_direct_messages WHERE rowid IN (
				SELECT rowid FROM modemdeck_direct_messages
				ORDER BY received_at_unix DESC, rowid DESC LIMIT -1 OFFSET ?)`, directHistory)
		return err
	})
	return added && err == nil, err
}

func (s *Store) DirectMessages(ctx context.Context, limit int) ([]DirectMessage, int, error) {
	var unread int
	if err := s.database.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM modemdeck_direct_messages WHERE is_read = 0 AND is_deleted = 0`,
	).Scan(&unread); err != nil {
		return nil, 0, fmt.Errorf("count direct messages: %w", err)
	}
	rows, err := s.database.QueryContext(ctx, `
		SELECT peer_id, message_id, peer_name, kind, line_label, sender, body,
			occurred_at_unix, received_at_unix, is_read
		FROM modemdeck_direct_messages WHERE is_deleted = 0
		ORDER BY occurred_at_unix DESC, rowid DESC LIMIT ?`, boundedLimit(limit))
	if err != nil {
		return nil, 0, fmt.Errorf("query direct messages: %w", err)
	}
	defer rows.Close()
	messages := make([]DirectMessage, 0)
	for rows.Next() {
		var message DirectMessage
		var occurred, received int64
		if err := rows.Scan(&message.PeerID, &message.MessageID, &message.PeerName, &message.Kind,
			&message.LineLabel, &message.Sender, &message.Body, &occurred, &received, &message.Read); err != nil {
			return nil, 0, fmt.Errorf("scan direct message: %w", err)
		}
		message.OccurredAt, message.ReceivedAt = time.Unix(occurred, 0).UTC(), time.Unix(received, 0).UTC()
		messages = append(messages, message)
	}
	return messages, unread, rowsError("read direct messages", rows.Err())
}

func (s *Store) ReadDirectMessages(ctx context.Context) error {
	if _, err := s.database.ExecContext(ctx,
		`UPDATE modemdeck_direct_messages SET is_read = 1 WHERE is_read = 0`); err != nil {
		return fmt.Errorf("mark direct messages read: %w", err)
	}
	return nil
}

// DeleteDirectMessages removes one message, or all with empty identifiers. The
// identifier stays, so that a repeated delivery does not bring it back.
func (s *Store) DeleteDirectMessages(ctx context.Context, peerID, messageID string) error {
	if _, err := s.database.ExecContext(ctx, `
		UPDATE modemdeck_direct_messages
		SET is_deleted = 1, is_read = 1, body = '', sender = '', line_label = ''
		WHERE (? = '' AND ? = '') OR (peer_id = ? AND message_id = ?)`,
		peerID, messageID, peerID, messageID); err != nil {
		return fmt.Errorf("delete direct messages: %w", err)
	}
	return nil
}
