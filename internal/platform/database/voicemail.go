// SPDX-License-Identifier: AGPL-3.0-only
package database

import (
	"context"
	"database/sql"
)

func ensureVoicemail(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `
 CREATE TABLE IF NOT EXISTS sip_mailboxes (
   line_id TEXT PRIMARY KEY REFERENCES modemdeck_lines(line_id) ON DELETE CASCADE ON UPDATE CASCADE,
   owner TEXT NOT NULL REFERENCES modemdeck_users(id) ON DELETE CASCADE ON UPDATE CASCADE,
   enabled INTEGER NOT NULL CHECK(enabled IN (0,1)),
   days INTEGER NOT NULL CHECK(days BETWEEN 1 AND 30),
   revision TEXT NOT NULL
 );
 CREATE TABLE IF NOT EXISTS sip_voicemail (
   id TEXT PRIMARY KEY,
   owner TEXT NOT NULL REFERENCES modemdeck_users(id) ON DELETE CASCADE ON UPDATE CASCADE,
   line_id TEXT NOT NULL REFERENCES modemdeck_lines(line_id) ON DELETE CASCADE ON UPDATE CASCADE,
   created INTEGER NOT NULL, expires INTEGER NOT NULL,
   samples BLOB NOT NULL CHECK(length(samples) BETWEEN 1 AND 15728640)
 );
 CREATE INDEX IF NOT EXISTS sip_voicemail_expiry ON sip_voicemail(expires);
 CREATE INDEX IF NOT EXISTS sip_voicemail_recipient ON sip_voicemail(owner,created DESC);
 CREATE INDEX IF NOT EXISTS sip_voicemail_line ON sip_voicemail(line_id);
 `)
	return err
}
