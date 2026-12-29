// SPDX-License-Identifier: AGPL-3.0-only
package hubbackup

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/human-agent65535/modemdeck/internal/platform/database"
)

// prepareMigration operates only on the verified, isolated staging tree. No
// account session, active peer grant, scheduled send or controller is cloned.
func prepareMigration(ctx context.Context, root string) error {
	if err := prepareSettings(filepath.Join(root, "homesim")); err != nil {
		return err
	}
	db, err := sql.Open("sqlite", filepath.Join(root, DatabaseEntryName))
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.ExecContext(ctx, "PRAGMA trusted_schema=OFF; PRAGMA secure_delete=ON; PRAGMA foreign_keys=ON"); err != nil {
		return err
	}
	// Remove all known triggers before changing data. InitializeSchema will
	// reinstall our definitions. Reject any other archive-supplied trigger.
	if _, err = db.ExecContext(ctx, `
 DROP TRIGGER IF EXISTS rustsimhub_keep_deleted;
 DROP TRIGGER IF EXISTS followup_sms_deleted;
 DROP TRIGGER IF EXISTS cancel_reminder_update;
 DROP TRIGGER IF EXISTS cancel_reminder_delete;`); err != nil {
		return err
	}
	var triggers int
	if err = db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema WHERE type='trigger'").Scan(&triggers); err != nil || triggers != 0 {
		return ErrIncompatibleVersion
	}
	if _, err = database.InitializeSchema(ctx, db); err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `
 DELETE FROM modemdeck_direct_deliveries;
 DELETE FROM modemdeck_direct_peer_lines;
 DELETE FROM modemdeck_direct_peers;
 DELETE FROM modemdeck_direct_settings;
 DELETE FROM modemdeck_web_push_deliveries;
 DELETE FROM modemdeck_web_push_subscriptions;
 DELETE FROM modemdeck_web_push_identity;
 DELETE FROM modemdeck_auth_sessions;
 DELETE FROM modemdeck_apple_push_deliveries;
 DELETE FROM modemdeck_ios_pairing_credentials;
 DELETE FROM modemdeck_notification_deliveries;
 DELETE FROM modemdeck_notification_events;
 DELETE FROM modemdeck_telegram_reply_bindings;
 UPDATE modemdeck_telegram_units SET enabled=0,bot_token_nonce=X'',bot_token_ciphertext=X'',token_hint='',verified_at=NULL;
 UPDATE modemdeck_proxy_instances SET enabled=0,password_nonce=X'',password_ciphertext=X'',applied_revision=0;
 DELETE FROM nassimhub_node_pq_pins;
 DELETE FROM nassimhub_node_hardware_sync;
 UPDATE nassimhub_node_sims SET present=0;
 UPDATE nassimhub_nodes SET pair_state='unpaired',certificate=NULL,usb_endpoint='',wifi_endpoint='',last_seen_at=NULL;
 DELETE FROM modemdeck_hardware_sync;
 DELETE FROM modemdeck_incoming_call_actions WHERE status IN ('pending','sending');
 UPDATE devices SET sim_inserted=0,signal_quality=NULL,last_seen=NULL;
 `)
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	var status string
	if err = db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&status); err != nil || status != "ok" {
		return ErrCorruptArchive
	}
	var violations int
	if err = db.QueryRowContext(ctx, "SELECT count(*) FROM pragma_foreign_key_check").Scan(&violations); err != nil || violations != 0 {
		return ErrCorruptArchive
	}
	return db.Close()
}

func prepareSettings(dir string) error {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := filepath.Join(dir, e.Name())
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > 16<<20 {
			return ErrCorruptArchive
		}
		raw, err := os.ReadFile(name)
		if err != nil || !json.Valid(raw) {
			return ErrCorruptArchive
		}
		if e.Name() == "hub-inbox.json" {
			// The inbox requires the old settings key. Do not make it the destination
			// inbox and block new messages on a machine with a different key.
			if err := os.Rename(name, name+".offline"); err != nil {
				return err
			}
			continue
		}
		if e.Name() != "forwarders.json" && e.Name() != "hub-ops.json" && e.Name() != "hub-sim-assets.json" {
			continue
		}
		var settings map[string]any
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if dec.Decode(&settings) != nil || settings == nil {
			return ErrCorruptArchive
		}
		pauseAutomaticActions(settings)
		data, err := json.Marshal(settings)
		if err != nil {
			return err
		}
		if err = os.WriteFile(name, data, 0600); err != nil {
			return err
		}
	}
	return nil
}

func pauseAutomaticActions(value any) {
	switch v := value.(type) {
	case []any:
		for _, entry := range v {
			pauseAutomaticActions(entry)
		}
	case map[string]any:
		for k, entry := range v {
			switch strings.ToLower(k) {
			case "enabled", "daily", "heartbeat", "assistant", "pushsummary", "backup", "autoquery":
				v[k] = false
			case "repair":
				v[k] = 0
			default:
				pauseAutomaticActions(entry)
			}
		}
	}
}
