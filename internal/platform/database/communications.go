package database

import (
	"context"
	"database/sql"
)

func ensureCommunications(ctx context.Context, db *sql.DB) error {
	if err := ensureVoicemail(ctx, db); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, `
 CREATE TABLE IF NOT EXISTS ai_preferences(
   owner TEXT PRIMARY KEY REFERENCES modemdeck_users(id) ON DELETE CASCADE ON UPDATE CASCADE,
   revision TEXT NOT NULL, sealed BLOB NOT NULL, quota_day TEXT NOT NULL DEFAULT '', used INTEGER NOT NULL DEFAULT 0,
   scheduled TEXT NOT NULL DEFAULT '', report BLOB
 );
 CREATE TABLE IF NOT EXISTS ai_provider(
   id INTEGER PRIMARY KEY CHECK(id=1), revision TEXT NOT NULL, sealed BLOB NOT NULL
 );
 CREATE TABLE IF NOT EXISTS contact_dial_rules(
   owner TEXT PRIMARY KEY REFERENCES modemdeck_users(id) ON DELETE CASCADE ON UPDATE CASCADE,
   revision INTEGER NOT NULL CHECK(revision>0), prefixes TEXT NOT NULL
 );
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
 CREATE TABLE IF NOT EXISTS communication_followups(
   owner TEXT NOT NULL REFERENCES modemdeck_users(id) ON DELETE CASCADE ON UPDATE CASCADE,
   kind TEXT NOT NULL CHECK(kind IN ('message','missed','failed','call')),
   sms_id INTEGER REFERENCES sms(id) ON DELETE CASCADE,
   call_id TEXT REFERENCES call_history(id) ON DELETE CASCADE,
   done INTEGER NOT NULL CHECK(done IN (0,1)),
   due_ms INTEGER NOT NULL CHECK(due_ms >= 0),
   changed_ms INTEGER NOT NULL,
   revision INTEGER NOT NULL CHECK(revision > 0),
   CHECK((kind IN ('missed','call') AND call_id IS NOT NULL AND sms_id IS NULL)
      OR (kind IN ('message','failed') AND call_id IS NULL AND sms_id IS NOT NULL)),
   UNIQUE(owner,sms_id), UNIQUE(owner,call_id)
 );
 CREATE INDEX IF NOT EXISTS followup_sms ON communication_followups(sms_id) WHERE sms_id IS NOT NULL;
 CREATE INDEX IF NOT EXISTS followup_calls ON communication_followups(call_id) WHERE call_id IS NOT NULL;
 CREATE INDEX IF NOT EXISTS followup_clock ON communication_followups(owner,due_ms) WHERE done=0 AND due_ms>0;
 CREATE TABLE IF NOT EXISTS communication_reminder_events(
  event_key TEXT PRIMARY KEY REFERENCES modemdeck_notification_events(event_key) ON DELETE CASCADE,
  owner TEXT NOT NULL, sms_id INTEGER, call_id TEXT,
  CHECK((sms_id IS NULL) != (call_id IS NULL)),
  UNIQUE(owner,sms_id), UNIQUE(owner,call_id)
 );
 CREATE TABLE IF NOT EXISTS communication_notice_reads(
  owner TEXT NOT NULL REFERENCES modemdeck_users(id) ON DELETE CASCADE ON UPDATE CASCADE,
  token TEXT NOT NULL, seen INTEGER NOT NULL, PRIMARY KEY(owner,token)
 );
 CREATE TRIGGER IF NOT EXISTS cancel_reminder_update BEFORE UPDATE ON communication_followups BEGIN
   DELETE FROM modemdeck_notification_events WHERE event_key IN (
    SELECT event_key FROM communication_reminder_events WHERE owner=OLD.owner AND (sms_id=OLD.sms_id OR call_id=OLD.call_id));
 END;
 CREATE TRIGGER IF NOT EXISTS cancel_reminder_delete BEFORE DELETE ON communication_followups BEGIN
   DELETE FROM modemdeck_notification_events WHERE event_key IN (
    SELECT event_key FROM communication_reminder_events WHERE owner=OLD.owner AND (sms_id=OLD.sms_id OR call_id=OLD.call_id));
 END;
 CREATE INDEX IF NOT EXISTS followup_failed_sms ON sms(line_id,id)
   WHERE type=2 AND delivery_status='failed' AND deleted_at IS NULL;
 CREATE INDEX IF NOT EXISTS followup_incoming_calls ON call_history(line_id,id)
   WHERE direction='incoming' AND active_at IS NULL;
 CREATE TRIGGER IF NOT EXISTS followup_sms_deleted AFTER UPDATE OF deleted_at ON sms
   WHEN NEW.deleted_at IS NOT NULL BEGIN
     DELETE FROM communication_followups WHERE sms_id=NEW.id;
   END;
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
