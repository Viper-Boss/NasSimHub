package database

import (
	"context"
	"database/sql"
	"fmt"
)

// Background Web Push. Like the peer receipt tables these are purely additive
// and are kept out of the legacy base-schema comparisons: every statement is
// idempotent, nothing existing is altered, and an older build restored over
// this database simply ignores them.
//
// A subscription is a child of the browser session that created it, so every
// way a session can end - sign-out, "log out this device", a password change,
// deleting the member - ends its notifications in the same statement.
const webPushTables = `
	CREATE TABLE IF NOT EXISTS modemdeck_web_push_identity (
		singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
		public_key TEXT NOT NULL,
		private_key_nonce BLOB NOT NULL,
		private_key_ciphertext BLOB NOT NULL,
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE IF NOT EXISTS modemdeck_web_push_subscriptions (
		id TEXT PRIMARY KEY,
		session_token_digest BLOB NOT NULL UNIQUE,
		endpoint TEXT NOT NULL UNIQUE,
		p256dh TEXT NOT NULL,
		auth_secret TEXT NOT NULL,
		show_content NUMERIC NOT NULL DEFAULT 0,
		language TEXT NOT NULL DEFAULT '',
		quiet_from INTEGER NOT NULL DEFAULT 0,
		quiet_to INTEGER NOT NULL DEFAULT 0,
		time_zone TEXT NOT NULL DEFAULT '',
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY (session_token_digest)
			REFERENCES modemdeck_auth_sessions(session_token_digest)
			ON DELETE CASCADE ON UPDATE CASCADE
	);
	CREATE TABLE IF NOT EXISTS modemdeck_web_push_deliveries (
		event_key TEXT NOT NULL,
		subscription_id TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'pending' CHECK (
			status IN ('pending', 'sending', 'accepted', 'failed', 'cancelled', 'expired')
		),
		attempt_token TEXT NOT NULL DEFAULT '',
		attempt_count INTEGER NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
		next_attempt_at DATETIME NOT NULL,
		expires_at DATETIME NOT NULL,
		last_error_class TEXT NOT NULL DEFAULT '',
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		PRIMARY KEY (event_key, subscription_id),
		FOREIGN KEY (event_key)
			REFERENCES modemdeck_notification_events(event_key)
			ON DELETE CASCADE ON UPDATE CASCADE,
		FOREIGN KEY (subscription_id)
			REFERENCES modemdeck_web_push_subscriptions(id)
			ON DELETE CASCADE ON UPDATE CASCADE
	);
	CREATE INDEX IF NOT EXISTS idx_modemdeck_web_push_pending
		ON modemdeck_web_push_deliveries(status, next_attempt_at);
	CREATE INDEX IF NOT EXISTS idx_modemdeck_web_push_subscription
		ON modemdeck_web_push_deliveries(subscription_id);`

func ensureWebPush(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, webPushTables); err != nil {
		return fmt.Errorf("create Web Push tables: %w", err)
	}
	return nil
}
