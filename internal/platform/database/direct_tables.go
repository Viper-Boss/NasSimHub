package database

import (
	"context"
	"database/sql"
	"fmt"
)

// Direct connections to other NAS (internal/direct). Additive and idempotent
// like the Web Push tables.
//
// Received messages name their sender by value, not by foreign key: unpairing
// must not delete messages that were already delivered.
const directTables = `
	CREATE TABLE IF NOT EXISTS modemdeck_direct_settings (
		singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
		enabled NUMERIC NOT NULL DEFAULT 1,
		name TEXT NOT NULL DEFAULT '',
		listen_port INTEGER NOT NULL,
		relay_enabled NUMERIC NOT NULL DEFAULT 0,
		identity_nonce BLOB NOT NULL,
		identity_ciphertext BLOB NOT NULL
	);
	CREATE TABLE IF NOT EXISTS modemdeck_direct_peers (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		certificate BLOB NOT NULL,
		exchange_key BLOB NOT NULL,
		nkn_address TEXT NOT NULL DEFAULT '',
		share_sms NUMERIC NOT NULL DEFAULT 0,
		share_calls NUMERIC NOT NULL DEFAULT 0,
		ended NUMERIC NOT NULL DEFAULT 0,
		created_at_unix INTEGER NOT NULL,
		last_seen_at_unix INTEGER NOT NULL DEFAULT 0
	);
	CREATE TABLE IF NOT EXISTS modemdeck_direct_peer_lines (
		peer_id TEXT NOT NULL,
		line_id TEXT NOT NULL,
		PRIMARY KEY (peer_id, line_id),
		FOREIGN KEY (peer_id) REFERENCES modemdeck_direct_peers(id) ON DELETE CASCADE,
		FOREIGN KEY (line_id) REFERENCES modemdeck_lines(line_id) ON DELETE CASCADE ON UPDATE CASCADE
	);
	CREATE INDEX IF NOT EXISTS idx_modemdeck_direct_peer_lines_line
		ON modemdeck_direct_peer_lines(line_id);
	CREATE TABLE IF NOT EXISTS modemdeck_direct_deliveries (
		event_key TEXT NOT NULL,
		peer_id TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'pending' CHECK (
			status IN ('pending', 'accepted', 'failed', 'cancelled', 'expired')
		),
		attempt_count INTEGER NOT NULL DEFAULT 0,
		next_attempt_at DATETIME NOT NULL,
		expires_at DATETIME NOT NULL,
		detail TEXT NOT NULL DEFAULT '',
		PRIMARY KEY (event_key, peer_id),
		FOREIGN KEY (event_key) REFERENCES modemdeck_notification_events(event_key)
			ON DELETE CASCADE ON UPDATE CASCADE,
		FOREIGN KEY (peer_id) REFERENCES modemdeck_direct_peers(id) ON DELETE CASCADE
	);
	CREATE INDEX IF NOT EXISTS idx_modemdeck_direct_pending
		ON modemdeck_direct_deliveries(peer_id, status, next_attempt_at);
	CREATE TABLE IF NOT EXISTS modemdeck_direct_messages (
		peer_id TEXT NOT NULL,
		message_id TEXT NOT NULL,
		peer_name TEXT NOT NULL,
		kind TEXT NOT NULL CHECK (kind IN ('incoming_sms', 'missed_call')),
		line_label TEXT NOT NULL,
		sender TEXT NOT NULL,
		body TEXT NOT NULL,
		occurred_at_unix INTEGER NOT NULL,
		received_at_unix INTEGER NOT NULL,
		is_read NUMERIC NOT NULL DEFAULT 0,
		is_deleted NUMERIC NOT NULL DEFAULT 0,
		PRIMARY KEY (peer_id, message_id)
	);
	CREATE INDEX IF NOT EXISTS idx_modemdeck_direct_messages_received
		ON modemdeck_direct_messages(received_at_unix);`

func ensureDirect(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, directTables); err != nil {
		return fmt.Errorf("create direct connection tables: %w", err)
	}
	return nil
}
