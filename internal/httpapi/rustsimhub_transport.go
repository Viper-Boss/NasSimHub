package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/human-agent65535/modemdeck/internal/rustsimbt"
	"github.com/human-agent65535/modemdeck/internal/rustsimlan"
)

func secureManagementRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if !strings.HasPrefix(r.RemoteAddr, "127.0.0.1:") && !strings.HasPrefix(r.RemoteAddr, "[::1]:") {
		return false
	}
	proto := r.Header.Get("X-Forwarded-Proto")
	return (proto == "" || proto == "https") && !strings.HasPrefix(r.Header.Get("Origin"), "http://")
}
func (api *API) rustSimHubTransport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if api.rustTransport == nil {
		writeError(w, 503, "rsh_unavailable", "RustSimHub transport is unavailable", "")
		return
	}
	if !rustSimHubBluetoothAdmin(w, r) {
		return
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data;") {
		api.rustSignedUpdate(w, r)
		return
	}
	var in struct {
		Standby         *standbyConfirmation     `json:"standby"`
		Changes         []rustsimbt.PolicyChange `json:"changes"`
		IMSEpoch        uint64                   `json:"ims_epoch"`
		PackageBytes    uint64                   `json:"package_bytes"`
		AllowUpdate     bool                     `json:"allow_update"`
		Revision        int64                    `json:"revision"`
		Address         string                   `json:"address"`
		Username        string                   `json:"username"`
		Password        string                   `json:"password"`
		Policy          *rustsimbt.Policy        `json:"policy"`
		Action          string                   `json:"action"`
		Rollout         *rolloutChange           `json:"rollout"`
		ID              string                   `json:"id"`
		Code            string                   `json:"code"`
		Paths           rustsimbt.Paths          `json:"paths"`
		ImportBluetooth bool                     `json:"import_bluetooth"`
		VoiceCheck      *rustsimbt.VoiceCheck    `json:"voice_check"`
		Manifest        string                   `json:"manifest"`
		Board           string                   `json:"board"`
		Target          rustsimbt.UpdateTarget   `json:"target"`
	}
	if !decodeJSONBodyWithLimit(w, r, &in, 8192) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 28*time.Second)
	defer cancel()
	switch in.Action {
	case "batch_policy_preview", "batch_policy_apply":
		if !secureManagementRequest(r) {
			writeError(w, 403, "rsh_https", "HTTPS required", "")
			return
		}
		if !api.updateBusy.TryLock() {
			writeError(w, 409, "rsh_busy", "Update busy", "")
			return
		}
		defer api.updateBusy.Unlock()
		if api.blockManualRollout(w) {
			return
		}
		if err := api.rustTransport.BatchPolicy(in.Changes, in.Action == "batch_policy_apply"); err != nil {
			writeError(w, 409, "rsh_policy_changed", "Refresh policy and try again", "")
			return
		}
		writeJSON(w, 200, map[string]any{"count": len(in.Changes)})
	case "rollout_status", "rollout_save", "rollout_pause", "rollout_check":
		api.manageRollout(w, r, in.Action, in.Rollout)
	case "configure_pilot":
		writeError(w, http.StatusGone, "rsh_manual_install", "Select devices and confirm installation", "")
	case "grant_update", "revoke_update", "update_receipt", "update_space", "update_retention":
		if !secureManagementRequest(r) || !api.updateBusy.TryLock() {
			writeError(w, 409, "rsh_busy", "HTTPS required or update busy", "")
			return
		}
		defer api.updateBusy.Unlock()
		if in.Action == "update_retention" {
			// Read the same pinned, delegated status even without a release.
			// Size affects only local estimates, which are never returned here.
			p, err := api.rustTransport.UpdateSpace(ctx, in.ID, in.Target, rustsimlan.MaxUpdateBytes)
			if err != nil || p == nil || len(p.Protected) == 0 || p.Protected[0] != in.Target.Installed {
				writeError(w, 409, "rsh_space_unavailable", "Retention inventory unavailable", "")
				return
			}
			writeJSON(w, 200, map[string]any{
				"protected_epochs": p.Protected, "reclaimable_bytes": p.Reclaimable, "available_bytes": p.Free,
			})
			return
		}
		if in.Action == "update_space" {
			plan, err := api.rustTransport.UpdateSpace(ctx, in.ID, in.Target, in.PackageBytes)
			if err != nil {
				writeError(w, 409, "rsh_space_unavailable", "Space estimate unavailable", "")
				return
			}
			writeJSON(w, 200, plan)
			return
		}
		if in.Action == "update_receipt" {
			receipt, e := api.rustTransport.UpdateReceipt(ctx, in.ID, in.Target)
			if e != nil {
				writeError(w, 409, "rsh_update_failed", "Receipt unavailable", "")
				return
			}
			api.hub.upgrades.receipt(in.ID, receipt)
			writeJSON(w, 200, receipt)
			return
		}
		if api.rustTransport.GrantUpdate(ctx, in.ID, in.Username, in.Password, in.Target, in.Action == "revoke_update") != nil {
			writeError(w, 409, "rsh_grant_failed", "Update authorization not confirmed", "")
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	case "cached_update":
		api.rustCachedUpdate(w, r, cachedUpdate{in.ID, in.Username, in.Password, in.Manifest, in.Board, in.Target})
	case "restore_paths":
		if !secureManagementRequest(r) {
			writeError(w, 403, "rsh_https", "HTTPS required", "")
			return
		}
		d, e := api.rustTransport.RestorePaths(ctx, in.ID, in.Revision)
		if e != nil {
			writeError(w, 409, "rsh_pair_failed", "Path restore not confirmed", "")
			return
		}
		writeJSON(w, 200, map[string]any{"device": d})
	case "restore_policy":
		if !secureManagementRequest(r) {
			writeError(w, 403, "rsh_https", "HTTPS required", "")
			return
		}
		d, e := api.rustTransport.RestorePolicy(in.ID, in.Revision)
		if e != nil {
			writeError(w, 409, "rsh_busy", "Policy restore not confirmed", "")
			return
		}
		writeJSON(w, 200, map[string]any{"device": d})
	case "release_list", "release_fetch":
		api.rustStickCatalog(w, r, in.Action == "release_fetch", in.ID)
	case "refresh_ims":
		if !secureManagementRequest(r) || api.rustTransport.RefreshIMS(ctx, in.ID, in.IMSEpoch) != nil {
			writeError(w, 409, "rsh_refresh_ims", "IMS refresh unavailable", "")
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	case "voice_check":
		if !secureManagementRequest(r) || in.VoiceCheck == nil || api.rustTransport.RecordVoiceCheck(in.ID, *in.VoiceCheck) != nil {
			writeError(w, 409, "rsh_voice_check", "Voice sample not accepted", "")
			return
		}
		writeJSON(w, 200, map[string]bool{"saved": true})
	case "alert_counts":
		counts, verified := api.rustTransport.AlertSummary()
		writeJSON(w, 200, map[string]any{"alerts": counts, "verified_clear": verified})
	case "list":
		writeJSON(w, 200, map[string]any{"devices": api.rustTransport.List(), "pilot": stickPilot{State: "off"}})
	case "discover":
		writeJSON(w, 200, map[string]any{"routes": rustsimbt.DiscoverNetwork(ctx)})
	case "standby_check", "standby_claim":
		if !secureManagementRequest(r) || in.Paths.WiFi == nil || in.Paths.USB != nil || in.Paths.Bluetooth != "" || in.ImportBluetooth || in.AllowUpdate || in.Password != "" {
			writeError(w, 400, "rsh_invalid", "Secure single-device standby request required", "")
			return
		}
		session, err := api.callLeaseHolder(ctx)
		if err != nil || isMobileRequest(r) || in.Standby == nil || in.Policy == nil {
			writeError(w, 403, "rsh_standby_session", "Admin web session and takeover details required", "")
			return
		}
		route := *in.Paths.WiFi
		route.Certificate = strings.ToLower(route.Certificate)
		target := standbyTarget{session, in.Standby.Direction, route, *in.Policy}
		if !target.valid() || !api.updateBusy.TryLock() {
			writeError(w, 409, "rsh_busy", "Invalid policy or update busy", "")
			return
		}
		defer api.updateBusy.Unlock()
		if api.blockManualRollout(w) {
			return
		}
		if in.Action == "standby_check" {
			if in.Code != "" || api.rustTransport.CheckStandby(ctx, route) != nil {
				writeError(w, 409, "rsh_standby_check", "Check network, device identity and existing bindings", "")
				return
			}
			ticket := api.standbyChecks.issue(target, time.Now())
			if ticket == "" {
				writeError(w, 409, "rsh_busy", "Try a new verification later", "")
				return
			}
			writeJSON(w, 200, map[string]any{"verified": true, "ticket": ticket})
			return
		}
		if !api.standbyChecks.consume(target, *in.Standby, time.Now()) {
			writeError(w, 409, "rsh_standby_confirm", "Verify again and confirm isolation, revocation and idle state", "")
			return
		}
		d, e := api.rustTransport.ClaimStandby(ctx, route, in.Code, *in.Policy)
		if e != nil {
			writeError(w, 409, "rsh_standby_unknown", "Refresh both devices before trying again", "")
			return
		}
		writeJSON(w, 200, map[string]any{"device": d})
	case "owner_pair", "policy":
		var d rustsimbt.DeviceView
		var e error
		if in.Policy == nil {
			writeError(w, 400, "rsh_policy", "Missing device policy", "")
			return
		}
		if in.Action == "policy" {
			d, e = api.rustTransport.UpdatePolicy(in.ID, *in.Policy)
		} else {
			if !secureManagementRequest(r) {
				writeError(w, 403, "rsh_https", "HTTPS required", "")
				return
			}
			d, e = api.rustTransport.PairOwner(ctx, in.Address, in.Username, in.Password, *in.Policy)
			if e == nil && in.AllowUpdate {
				if target, ok := stickTarget(d); ok && api.updateBusy.TryLock() {
					_ = api.rustTransport.GrantUpdate(ctx, d.ID, in.Username, in.Password, target, false)
					api.updateBusy.Unlock()
				}
			}
			in.Password = ""
		}
		if e != nil {
			code := "rsh_pair_failed"
			switch {
			case errors.Is(e, rustsimbt.ErrInvalid):
				code = "rsh_invalid"
			case errors.Is(e, rustsimbt.ErrAlreadyPaired):
				code = "rsh_duplicate"
			case errors.Is(e, rustsimbt.ErrDenied):
				code = "rsh_denied"
			case errors.Is(e, rustsimbt.ErrEnrollmentBusy):
				code = "rsh_busy"
			case errors.Is(e, rustsimbt.ErrUnknown):
				code = "rsh_unknown"
			}
			writeError(w, 409, code, "RustSimHub request not confirmed", "")
			return
		}
		writeJSON(w, 200, map[string]any{"device": d})
	case "pair":
		var credential *rustsimbt.Credential
		if in.ImportBluetooth {
			if api.rustSimHubBluetooth == nil {
				writeError(w, 400, "rsh_invalid", "No existing Bluetooth profiles", "")
				return
			}
			configs, e := rustsimbt.LoadPeerConfigs(api.rustSimHubBluetooth.profiles)
			if e == nil {
				for _, c := range configs {
					if strings.EqualFold(c.Peer, in.Paths.Bluetooth) {
						key := c.Credential
						credential = &key
						break
					}
				}
			}
			if credential == nil {
				writeError(w, 400, "rsh_invalid", "No matching Bluetooth profile", "")
				return
			}
		}
		if in.Policy == nil {
			p := rustsimbt.DefaultPolicy()
			in.Policy = &p
		}
		d, e := api.rustTransport.AddWithPolicy(ctx, in.Paths, in.Code, credential, *in.Policy)
		if e != nil {
			code := "rsh_pair_failed"
			if errors.Is(e, rustsimbt.ErrUnknown) {
				code = "rsh_unknown"
			} else if errors.Is(e, rustsimbt.ErrAlreadyPaired) {
				code = "rsh_duplicate"
			}
			writeError(w, 409, code, "RustSimHub pairing could not be confirmed", "")
			return
		}
		writeJSON(w, 200, map[string]any{"device": d})
	case "remove":
		if e := api.rustTransport.Remove(in.ID); e != nil {
			writeError(w, 409, "rsh_busy", "Cannot remove an active device", "")
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	case "paths":
		device, e := api.rustTransport.UpdatePaths(ctx, in.ID, in.Paths)
		if e != nil {
			writeError(w, 409, "rsh_pair_failed", "No authenticated path or a call is active", "")
			return
		}
		writeJSON(w, 200, map[string]any{"device": device})
	default:
		writeError(w, 400, "rsh_invalid", "Invalid action", "")
	}
}
