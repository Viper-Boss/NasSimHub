package database

import (
	"context"
	"database/sql"
)

func ensureCommunications(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `
 CREATE TABLE IF NOT EXISTS sms_dispatch_trace(
   sms_id INTEGER PRIMARY KEY REFERENCES sms(id) ON DELETE CASCADE,
   gate TEXT NOT NULL DEFAULT '' CHECK(gate IN ('','nas','node_gated','otp_gated','no_channel')),
   gate_at INTEGER NOT NULL DEFAULT 0,
   node BLOB, node_at INTEGER NOT NULL DEFAULT 0, pending INTEGER NOT NULL DEFAULT 0
 );
 CREATE TABLE IF NOT EXISTS sms_library_rules(
   owner TEXT PRIMARY KEY REFERENCES modemdeck_users(id) ON DELETE CASCADE ON UPDATE CASCADE,
   nonce BLOB NOT NULL, payload BLOB NOT NULL
 );
 CREATE TABLE IF NOT EXISTS sms_library_labels(
   owner TEXT NOT NULL REFERENCES modemdeck_users(id) ON DELETE CASCADE ON UPDATE CASCADE,
   message INTEGER NOT NULL REFERENCES sms(id) ON DELETE CASCADE,
   label TEXT NOT NULL CHECK(label IN ('junk','keep')), PRIMARY KEY(owner,message)
 );
 CREATE TABLE IF NOT EXISTS sms_library_archive(
   id INTEGER PRIMARY KEY AUTOINCREMENT,
   owner TEXT NOT NULL REFERENCES modemdeck_users(id) ON DELETE CASCADE ON UPDATE CASCADE,
   line_id TEXT NOT NULL, stamp TEXT NOT NULL, digest BLOB NOT NULL,
   nonce BLOB NOT NULL, payload BLOB NOT NULL, UNIQUE(owner,line_id,digest)
 );
 CREATE INDEX IF NOT EXISTS sms_library_archive_by_line ON sms_library_archive(owner,line_id,id);
 CREATE TABLE IF NOT EXISTS recording_protection(
  segment TEXT PRIMARY KEY REFERENCES modemdeck_call_recordings(id) ON DELETE RESTRICT,
  protected_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
 );
 CREATE TABLE IF NOT EXISTS node_incidents(
   peer BLOB PRIMARY KEY CHECK(length(peer)=32),
   samples BLOB NOT NULL CHECK(length(samples)<=32768)
 );
 `)
	return err
}
