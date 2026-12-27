// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"time"
)

type ForwardDecision struct {
	ID         int64
	Line, Gate string
}

// Only the first decision describes ingestion. Re-evaluating current policy
// would falsely rewrite history after a SIM move, pause or owner change.
func (s *Store) RecordForwardDecisions(ctx context.Context, batch []ForwardDecision) error {
	if len(batch) == 0 {
		return nil
	}
	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stamp := time.Now().UnixMilli()
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO sms_dispatch_trace(sms_id,gate,gate_at)
 SELECT id,?,? FROM sms WHERE id=? AND line_id=? AND type=1 AND deleted_at IS NULL
 ON CONFLICT(sms_id) DO UPDATE SET gate=excluded.gate,gate_at=excluded.gate_at
 WHERE gate=''`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, d := range batch {
		if d.ID < 1 {
			continue
		}
		if _, err = stmt.ExecContext(ctx, d.Gate, stamp, d.ID, d.Line); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) MarkNoForwardChannel(ctx context.Context, id int64, line string) error {
	_, err := s.database.ExecContext(ctx, `UPDATE sms_dispatch_trace SET gate='no_channel'
        WHERE sms_id=? AND gate='nas' AND gate_at>=? AND EXISTS (
        SELECT 1 FROM sms WHERE id=sms_dispatch_trace.sms_id AND type=1 AND line_id=? AND deleted_at IS NULL)`,
		id, time.Now().Add(-time.Minute).UnixMilli(), line)
	return err
}
