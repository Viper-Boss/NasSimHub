package store

import (
	"context"
	"database/sql"
	"errors"
	"github.com/human-agent65535/modemdeck/internal/smstrace"

	"github.com/human-agent65535/modemdeck/internal/auth"
)

// SMSEvidence contains no content, identifiers or channel settings.
type SMSEvidence struct {
	Timeline   *smstrace.Timeline    `json:"timeline,omitempty"`
	Direction  string                `json:"direction"`
	Read       *bool                 `json:"read,omitempty"`
	SharedRead *bool                 `json:"shared_read,omitempty"`
	Receipt    MessageDeliveryStatus `json:"receipt,omitempty"`
	Trackable  bool                  `json:"trackable,omitempty"`
}

// Use the same per-viewer ingestion watermark and admin-only shared read
// markers as MessageThreads. A manual reminder on a thread does not unread
// each individual message.
func (s *Store) SMSEvidence(ctx context.Context, line, peer string, id int64) (SMSEvidence, bool, error) {
	p, ok := auth.PrincipalFromContext(ctx)
	if !ok || !p.CanAccessLine(line) || id <= 0 {
		return SMSEvidence{}, false, nil
	}
	var kind int
	var read, shared, trackable bool
	var status MessageDeliveryStatus
	var trace smstrace.Timeline
	var node []byte
	var stamp int64
	err := s.database.QueryRowContext(ctx, `
 SELECT sms.type, sms.id <= COALESCE(state.last_read_sms_id,0),
 CASE WHEN ? THEN EXISTS (SELECT 1 FROM rustsimhub_sms_reads rr WHERE rr.sms_id=sms.id) ELSE 0 END,
 COALESCE(sms.delivery_status,''),COALESCE(sms.delivery_report_trackable,0),
 COALESCE(CAST(sms.timestamp AS TEXT),''),COALESCE(CAST(sms.created_at AS TEXT),''),
 COALESCE(d.gate,''),COALESCE(d.gate_at,0),d.node,COALESCE(d.node_at,0)
 FROM sms LEFT JOIN modemdeck_user_message_thread_state AS state
 ON state.user_id=? AND state.line_id=sms.line_id AND state.peer=sms.peer
 LEFT JOIN sms_dispatch_trace d ON d.sms_id=sms.id
 WHERE sms.id=? AND sms.line_id=? AND sms.peer=? AND sms.deleted_at IS NULL`, p.IsAdmin(), p.UserID, id, line, peer).Scan(&kind, &read, &shared, &status, &trackable, &trace.Received, &trace.Observed, &trace.Gate, &trace.GateAt, &node, &stamp)
	if errors.Is(err, sql.ErrNoRows) {
		return SMSEvidence{}, false, nil
	}
	if err != nil {
		return SMSEvidence{}, false, err
	}
	switch kind {
	case 1:
		read = read || shared
		out := SMSEvidence{Direction: "incoming", Read: &read}
		if p.IsAdmin() {
			out.SharedRead = &shared
			trace.SetNode(node, stamp)
			out.Timeline = &trace
		}
		return out, true, nil
	case 2:
		switch status {
		case MessageDeliveryDelivered, MessageDeliveryFailed, MessageDeliverySubmitted:
		default:
			status = MessageDeliveryUnknown
		}
		return SMSEvidence{Direction: "outgoing", Receipt: status, Trackable: trackable}, true, nil
	}
	return SMSEvidence{}, false, nil
}
