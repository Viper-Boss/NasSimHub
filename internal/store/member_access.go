// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"time"
)

type MemberAccessEvent struct {
	At        int64  `json:"at"`
	Actor     string `json:"actor"`
	Operation string `json:"operation"`
	Status    int    `json:"status"`
	Client    string `json:"client"`
}

// Persist only internal account IDs, server-defined categories, status and time.
// No path, query, username, token, IP, user agent, body or error text is read.
func (s *Store) RecordMemberAccess(ctx context.Context, e MemberAccessEvent) error {
	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO member_access_events(at_ms,actor,operation,status,client)
 VALUES(?,COALESCE((SELECT id FROM modemdeck_users WHERE id=?),''),?,?,?)`, time.Now().UnixMilli(), e.Actor, e.Operation, e.Status, e.Client); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM member_access_events WHERE seq<=(SELECT MAX(seq)-500 FROM member_access_events)`); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) MemberAccessEvents(ctx context.Context) ([]MemberAccessEvent, error) {
	rows, err := s.database.QueryContext(ctx, `SELECT at_ms,actor,operation,status,client FROM member_access_events ORDER BY seq DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MemberAccessEvent{}
	for rows.Next() {
		var e MemberAccessEvent
		if err = rows.Scan(&e.At, &e.Actor, &e.Operation, &e.Status, &e.Client); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) RevokeMemberAccess(ctx context.Context, id string) error {
	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var member bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM modemdeck_users WHERE role='member' AND id=?)", id).Scan(&member); err != nil {
		return err
	}
	if !member {
		return ErrUserNotFound
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM modemdeck_auth_sessions WHERE user_id=?", id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM modemdeck_ios_pairing_credentials WHERE user_id=?", id); err != nil {
		return err
	}
	return tx.Commit()
}
