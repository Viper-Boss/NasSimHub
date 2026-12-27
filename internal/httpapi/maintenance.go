// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"time"
)

func (o hubOptions) validWindow() bool {
	for _, value := range []string{o.MaintenanceFrom, o.MaintenanceTo} {
		v, err := time.Parse("15:04", value)
		if err != nil || v.Format("15:04") != value {
			return false
		}
	}
	return !o.Maintenance || o.MaintenanceFrom != o.MaintenanceTo
}
func (o hubOptions) permitsMaintenance(now time.Time) bool {
	if !o.Maintenance {
		return true
	}
	if !o.validWindow() {
		return false
	}
	local := o.local(now).Format("15:04")
	if o.MaintenanceFrom > o.MaintenanceTo {
		return local >= o.MaintenanceFrom || local < o.MaintenanceTo
	}
	return local >= o.MaintenanceFrom && local < o.MaintenanceTo
}
func (api *API) automaticWorkHold(now time.Time) string {
	h := &api.hub
	h.mu.Lock()
	opt, busy := h.options, h.busy || len(h.jobs) > 0
	h.mu.Unlock()
	if !opt.permitsMaintenance(now) {
		return "maintenanceWindow"
	}
	if busy {
		return "maintenanceBusy"
	}
	if api.communications != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		if calls, err := api.communications.ActiveCalls(ctx); err != nil || len(calls) > 0 {
			return "maintenanceBusy"
		}
	}
	return ""
}

func (f *fleetRollout) deferAutomatic(s *rolloutState, now time.Time) bool {
	if f.maintenance == nil {
		return false
	}
	why := f.maintenance(now)
	if why != "" {
		s.Reason = why
		s.Next = 0
		return true
	}
	if s.Reason == "maintenanceWindow" || s.Reason == "maintenanceBusy" {
		s.Reason = ""
		s.Started = now.Unix()
	}
	return false
}
