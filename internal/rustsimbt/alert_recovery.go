// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import "slices"

// The absence of a symptom is not recovery while its measurement is absent.
// Both the NAS notification worker and the browser use these criteria.
func (d DeviceView) ConfirmedClear(code string) bool {
	v := d.Diagnostics
	if !d.Online || v.Availability.State != "online" || v.Layers.Management != "online" || slices.Contains(v.Alerts, code) {
		return false
	}
	switch code {
	case "offline", "line_pending", "stale_link":
		return true
	case "ims_pending":
		return v.Layers.IMS == "volte" || v.Layers.IMS == "vowifi"
	case "network":
		return d.Registered
	case "sim_locked", "sim_absent":
		return v.Layers.SIM == "ready"
	case "hot":
		return d.Resources.Temperature != nil && *d.Resources.Temperature < 75
	case "modem_reset":
		if v.SystemHealth == nil || v.SystemHealth.Radio == nil {
			return false
		}
		r := v.SystemHealth.Radio
		if r.Resets == nil {
			return false
		}
		return *r.Resets == 0 || (r.Last != nil && r.Recovery != nil && *r.Last <= d.Resources.Uptime && *r.Recovery <= d.Resources.Uptime-*r.Last)
	case "disk_risk", "disk_warning", "slow_stop", "recovery_paused", "boot_fault":
		return v.SystemHealth != nil
	case "space":
		return d.Resources.AppFree != nil && d.Resources.AppTotal != nil && *d.Resources.AppFree <= *d.Resources.AppTotal && *d.Resources.AppFree > 32<<20
	case "data":
		return d.Resources.DataFree != nil && d.Resources.DataTotal != nil && *d.Resources.DataFree <= *d.Resources.DataTotal && *d.Resources.DataFree > *d.Resources.DataTotal/20
	case "sms":
		return d.Registered && d.Policy.Sync && (v.Layers.SMS == "ready" || v.Layers.SMS == "receive")
	case "storage_error", "restart":
		return d.Resources.Uptime > 0
	}
	return false
}

// An aggregate may describe a recovery only if all nodes can confirm it.
// A per-device notice is still possible when an unrelated node is offline.
func clearCandidates() []string {
	return []string{"offline", "line_pending", "stale_link", "ims_pending", "network", "sim_locked", "sim_absent", "hot", "modem_reset", "disk_risk", "disk_warning", "slow_stop", "recovery_paused", "boot_fault", "space", "data", "sms", "storage_error", "restart"}
}
