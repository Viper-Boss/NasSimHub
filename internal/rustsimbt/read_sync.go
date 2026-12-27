package rustsimbt

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"github.com/human-agent65535/modemdeck/internal/smstrace"
	"strings"
	"time"

	"github.com/human-agent65535/modemdeck/internal/airsimproto"
)

// No cache shared by model, endpoint address or a previous SIM generation.
func currentNumber(first, last LineStatus, legacy string) string {
	if first.LineEpoch == 0 || first.LineEpoch != last.LineEpoch || last.CellularState != "registered" {
		return ""
	}
	n := strings.TrimSpace(last.PhoneNumber)
	if n == "" {
		n = strings.TrimSpace(first.PhoneNumber)
	}
	if n == "" && first.ReadSync == 0 && last.ReadSync == 0 {
		n = strings.TrimSpace(legacy)
	}
	if strings.HasPrefix(n, "+") {
		digits := strings.TrimPrefix(n, "+")
		if len(digits) < 3 || len(digits) > 15 || strings.Trim(digits, "0123456789") != "" {
			return ""
		}
		return n
	}
	if strings.Trim(n, "0123456789") != "" {
		return ""
	}
	switch {
	case len(n) == 11 && n[0] == '1':
		return "+86" + n
	case len(n) == 13 && strings.HasPrefix(n, "86"),
		len(n) == 11 && strings.HasPrefix(n, "852"),
		len(n) == 12 && strings.HasPrefix(n, "351"):
		return "+" + n
	}
	return n
}

// Receipt state only moves forward. Never advance a thread watermark when
// a single message was delivered, even if it was the newest in that thread.
func markSMS(ctx context.Context, tx *sql.Tx, id int64, synced bool) error {
	res, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO rustsimhub_sms_reads(sms_id,synced) VALUES(?,?)", id, synced)
	if err != nil {
		return err
	}
	changed, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 1 {
		_, err = tx.ExecContext(ctx, `UPDATE sms_contacts SET unread_count=max(0,unread_count-1)
			WHERE (line_id,peer)=(SELECT line_id,peer FROM sms WHERE id=?)`, id)
	} else if synced {
		_, err = tx.ExecContext(ctx, "UPDATE rustsimhub_sms_reads SET synced=1 WHERE sms_id=? AND synced=0", id)
	}
	return err
}

func (f *Fleet) ConfirmSMS(ctx context.Context, id int64, line string) error {
	if f.db == nil || id <= 0 || line == "" {
		return nil
	}
	tx, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var found int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM sms WHERE id=? AND line_id=? AND type=1 AND deleted_at IS NULL
		AND endpoint_line_id LIKE 'nsh:rsh-%' AND endpoint_message_id LIKE 'rsh-message:%'`, id, line).Scan(&found)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	if err = markSMS(ctx, tx, id, false); err != nil {
		return err
	}
	return tx.Commit()
}

const smsPage = `SELECT s.id,s.endpoint_message_id,r.sms_id IS NOT NULL
	FROM sms s LEFT JOIN rustsimhub_sms_reads r ON r.sms_id=s.id
 LEFT JOIN sms_dispatch_trace d ON d.sms_id=s.id
	WHERE s.endpoint_line_id=? AND s.id>? AND s.type=1 AND s.deleted_at IS NULL
	AND s.endpoint_message_id LIKE 'rsh-message:%' AND (COALESCE(r.synced,0)=0 OR
    (d.pending=1 AND d.node_at>(unixepoch()-86400)*1000) OR
    (d.node IS NULL AND d.gate_at>(unixepoch()-300)*1000))
	ORDER BY s.id LIMIT 32`

const missed = `direction='incoming' AND active_at IS NULL AND phase IN ('ended','failed')
	AND COALESCE(end_reason,'')<>'rejected' AND COALESCE(failure_code,'')<>'rejected'`

const callPage = `SELECT h.rowid,h.endpoint_call_id,h.read_at IS NOT NULL OR EXISTS(
	SELECT 1 FROM modemdeck_user_call_state r JOIN modemdeck_users u ON u.id=r.user_id
	WHERE r.call_id=h.id AND r.is_read=1 AND u.role='admin')
	FROM call_history h WHERE h.endpoint_line_id=? AND h.rowid>? AND h.endpoint_call_id<>'' AND ` +
	missed + ` ORDER BY h.rowid LIMIT 32`

func readPage(ctx context.Context, db *sql.DB, query, endpoint string, after int64, batch map[string]bool) (int64, error) {
	rows, err := db.QueryContext(ctx, query, endpoint, after)
	if err != nil {
		return after, err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var read bool
		if err := rows.Scan(&after, &key, &read); err != nil {
			return after, err
		}
		batch[key] = read
	}
	if len(batch) < 32 {
		after = 0
	}
	return after, rows.Err()
}

type peerReads struct {
	Delivery     map[string]smstrace.Delivery `json:"delivery"`
	Epoch        uint64
	SMS          map[string]bool
	Calls        map[string]bool
	Missed       [][3]string
	MissedBefore int64    `json:"missed_before"`
	MissedReads  []string `json:"missed_reads"`
}

// Both lists contain only IDs that are already visible to this paired NAS.
// A false value asks for current state and can never reverse an earlier read.
func (f *Fleet) syncReads(ctx context.Context, p *managedPeer) error {
	policy := p.profile.settings()
	sms, calls := map[string]bool{}, map[string]bool{}
	var nextSMS, nextCall int64
	var err error
	if policy.Sync {
		nextSMS, err = readPage(ctx, f.db, smsPage, p.line.ID, p.afterSMS, sms)
		if err != nil {
			return err
		}
	}
	if policy.Calls {
		nextCall, err = readPage(ctx, f.db, callPage, p.line.ID, p.afterCall, calls)
		if err != nil {
			return err
		}
	} else if len(sms) == 0 {
		p.afterSMS = nextSMS
		return nil
	}
	var envelope struct{ Proof, Payload string }
	nonce, err := p.client.exchange(ctx, false, "POST", "/api/read-sync", map[string]any{
		"expected_line_epoch": p.epoch, "sms": sms, "include_delivery": policy.Sync, "calls": calls, "include_missed": policy.Calls, "missed_before": p.missedBefore,
	}, &envelope)
	if err != nil {
		return err
	}
	proof := airsimproto.Sign(p.client.credential.Key[:], "read-sync-v1\n"+nonce+"\n"+envelope.Payload)
	var reply peerReads
	if !hmac.Equal([]byte(proof), []byte(envelope.Proof)) ||
		json.Unmarshal([]byte(envelope.Payload), &reply) != nil || reply.Epoch != p.epoch || len(reply.Missed) > 24 || len(reply.MissedReads) > 24 || reply.MissedBefore < 0 ||
		(p.missedBefore > 0 && reply.MissedBefore >= p.missedBefore) {
		return ErrInvalid
	}
	if !policy.Calls {
		reply.Missed = nil
		reply.MissedReads = nil
		reply.MissedBefore = 0
	}
	if err := f.applyReads(ctx, p.line.ID, p.line.SIMIdentifier, sms, calls, reply); err != nil {
		return err
	}
	p.afterSMS, p.afterCall, p.missedBefore = nextSMS, nextCall, reply.MissedBefore
	return nil
}

func (f *Fleet) applyReads(ctx context.Context, endpoint, sim string, sms, calls map[string]bool, reply peerReads) error {
	tx, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for key := range sms {
		delivery := reply.Delivery[key]
		if !reply.SMS[key] && !delivery.Valid() {
			continue
		}
		var id int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM sms WHERE endpoint_line_id=? AND endpoint_message_id=?
			AND type=1 AND deleted_at IS NULL`, endpoint, key).Scan(&id)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return err
		}
		if err := smstrace.SaveDelivery(ctx, tx, id, delivery); err != nil {
			return err
		}
		if !reply.SMS[key] {
			continue
		}
		if err := markSMS(ctx, tx, id, true); err != nil {
			return err
		}
	}
	// Only positive receipts for records in this authenticated page are accepted.
	pageReads := make(map[string]bool, len(reply.MissedReads))
	for _, key := range reply.MissedReads {
		pageReads[key] = true
	}
	readCalls := make(map[string]bool, len(calls)+len(reply.MissedReads))
	for key := range calls {
		if reply.Calls[key] {
			readCalls[key] = true
		}
	}
	for _, row := range reply.Missed {
		if err := importMissed(ctx, tx, endpoint, sim, row); err != nil {
			return err
		}
		if pageReads[row[0]] {
			readCalls[row[0]] = true
		}
	}
	for key := range readCalls {
		if _, err := tx.ExecContext(ctx, `UPDATE call_history SET read_at=COALESCE(read_at,CURRENT_TIMESTAMP)
			WHERE endpoint_line_id=? AND endpoint_call_id=? AND `+missed, endpoint, key); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO modemdeck_user_call_state(user_id,call_id,is_read)
			SELECT u.id,h.id,1 FROM modemdeck_users u CROSS JOIN call_history h
			WHERE u.role='admin' AND h.endpoint_line_id=? AND h.endpoint_call_id=? AND `+missed+`
			ON CONFLICT(user_id,call_id) DO UPDATE SET is_read=1,updated_at=CURRENT_TIMESTAMP WHERE modemdeck_user_call_state.is_read<>1`, endpoint, key); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Even a call shorter than the polling interval may generate a missed event.
// Remember imports separately so a subsequent user deletion stays deleted.
func importMissed(ctx context.Context, tx *sql.Tx, endpoint, sim string, row [3]string) error {
	key, number, ended := row[0], row[1], row[2]
	if _, err := time.Parse(time.RFC3339, ended); err != nil || len(key) != 36 || len(number) > 128 {
		return nil
	}
	sum := sha256.Sum256([]byte(endpoint + "\x00" + key))
	id := "call_" + hex.EncodeToString(sum[:16])
	// A live observation may have created this row before the modem exposed
	// the caller ID. Only fill an empty number for this exact paired call.
	number = strings.TrimSpace(number)
	if number != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE call_history SET
			remote_number=CASE WHEN remote_number='' THEN ? ELSE remote_number END,
			reported_remote_number=CASE WHEN reported_remote_number='' THEN ? ELSE reported_remote_number END
			WHERE id=? AND endpoint_line_id=? AND endpoint_call_id=? AND line_iccid=?
			  AND `+missed, number, number, id, endpoint, key, sim); err != nil {
			return err
		}
	}
	res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO rustsimhub_call_imports(id)
		SELECT ? FROM sim_cards WHERE iccid=? AND line_id<>''`, id, sim)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO call_history(id,line_id,endpoint_line_id,endpoint_call_id,
		line_iccid,direction,phase,remote_number,reported_remote_number,created_at,updated_at,ended_at)
		SELECT ?,line_id,?,?,iccid,'incoming','ended',?,?,?,?,? FROM sim_cards WHERE iccid=?`,
		id, endpoint, key, number, number, ended, ended, ended, sim)
	return err
}
