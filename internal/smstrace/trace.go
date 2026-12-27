// SPDX-License-Identifier: AGPL-3.0-only
// Package smstrace carries bounded, content-free forwarding observations.
// Delivery at a service does not establish handset delivery or user read state.
package smstrace

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

type Delivery struct {
	Queued        int    `json:"queued"`
	InFlight      int    `json:"in_flight"`
	Confirmed     int    `json:"confirmed"`
	Failed        int    `json:"failed"`
	Unknown       int    `json:"unknown"`
	Cancelled     int    `json:"cancelled"`
	LastConfirmed int64  `json:"last_confirmed,omitempty"`
	FirstQueued   int64  `json:"first_queued,omitempty"`
	LastRequeued  int64  `json:"last_requeued,omitempty"`
	Channel       string `json:"channel,omitempty"`
	Rule          int    `json:"rule,omitempty"`
}

func (d Delivery) Valid() bool {
	total := 0
	for _, v := range []int{d.Queued, d.InFlight, d.Confirmed, d.Failed, d.Unknown, d.Cancelled} {
		if v < 0 || v > 100000 {
			return false
		}
		total += v
	}
	for _, v := range []int64{d.FirstQueued, d.LastRequeued, d.LastConfirmed} {
		if v < 0 || v >= 253402300800 {
			return false
		}
	}
	switch d.Channel {
	case "", "bark", "webhook", "dingtalk", "feishu", "wecom", "telegram", "serverchan", "pushplus", "gotify", "email":
	default:
		return false
	}
	if total != 1 && (d.Channel != "" || d.Rule != 0) {
		return false
	}
	return total > 0 && d.Rule >= 0 && d.Rule <= 4096 && (d.Confirmed != 0 || d.LastConfirmed == 0)
}

type Timeline struct {
	Received string    `json:"received,omitempty"`
	Observed string    `json:"observed,omitempty"`
	Gate     string    `json:"gate,omitempty"`
	GateAt   int64     `json:"gate_at,omitempty"`
	Node     *Delivery `json:"node,omitempty"`
	NodeAt   int64     `json:"node_at,omitempty"`
}

func (t *Timeline) SetNode(raw []byte, stamp int64) {
	var d Delivery
	if stamp > 0 && json.Unmarshal(raw, &d) == nil && d.Valid() {
		t.Node = &d
		t.NodeAt = stamp
	}
}

func SaveDelivery(ctx context.Context, tx *sql.Tx, id int64, d Delivery) error {
	if !d.Valid() {
		return nil
	}
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	pending := d.Queued+d.InFlight > 0
	_, err = tx.ExecContext(ctx, `INSERT INTO sms_dispatch_trace(sms_id,node,node_at,pending) VALUES(?,?,?,?)
 ON CONFLICT(sms_id) DO UPDATE SET node=excluded.node,node_at=excluded.node_at,pending=excluded.pending
 WHERE node IS NULL OR node<>excluded.node`, id, data, time.Now().UnixMilli(), pending)
	return err
}
