// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"time"
)

// Only the first decision describes ingestion. Re-evaluating current policy
// would falsely rewrite history after a SIM move, pause or owner change.
func (s *Store) RecordForwardDecision(ctx context.Context, id int64, line, decision string) error {
	_, err := s.database.ExecContext(ctx, `INSERT INTO sms_dispatch_trace(sms_id,gate,gate_at)
 SELECT id,?,? FROM sms WHERE id=? AND line_id=? AND type=1 AND deleted_at IS NULL
 ON CONFLICT(sms_id) DO UPDATE SET gate=excluded.gate,gate_at=excluded.gate_at
 WHERE gate=''`, decision, time.Now().UnixMilli(), id, line)
	return err
}
