package database

import (
	"context"
	"database/sql"
)

func ensureCommunications(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `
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
