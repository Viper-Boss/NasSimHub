package database

import (
	"context"
	"database/sql"
)

func ensureCommunications(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `
 CREATE TABLE IF NOT EXISTS node_incidents(
   peer BLOB PRIMARY KEY CHECK(length(peer)=32),
   samples BLOB NOT NULL CHECK(length(samples)<=32768)
 );
 `)
	return err
}
