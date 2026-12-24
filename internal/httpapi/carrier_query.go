// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/human-agent65535/modemdeck/internal/airsimgw"
	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/communication"
	"github.com/human-agent65535/modemdeck/internal/store"
)

// Account-specific commands are never accepted from the UI or an SMS reply.
type carrierMenu struct {
	Number  string `json:"number"`
	Balance string `json:"balance"`
	Usage   string `json:"usage"`
}

func menuForOperator(operator string) carrierMenu {
	switch strings.ToLower(strings.ReplaceAll(strings.TrimSpace(operator), " ", "")) {
	case "46000", "46002", "46004", "46007", "46008", "中国移动", "中国移动通信", "cmcc", "chinamobile":
		return carrierMenu{"10086", "查话费", "查流量"}
	case "46001", "46006", "46009", "中国联通", "中国联合网络通信", "chinaunicom", "chn-unicom", "cucc":
		return carrierMenu{"10010", "CXYE", "CXTCYL"}
	case "46003", "46005", "46011", "中国电信", "chinatelecom", "ctcc":
		return carrierMenu{"10001", "102", "108"}
	}
	return carrierMenu{}
}

type carrierPolicy struct {
	Enabled bool   `json:"enabled"`
	Days    int    `json:"days"`
	Query   string `json:"query"`
	Last    int64  `json:"last"`
	Result  string `json:"result"`
}

type carrierRule struct {
	carrierPolicy
	Owner   string `json:"owner"`
	Binding string `json:"binding"`
}

type carrierState struct {
	Revision int64                  `json:"revision"`
	Rules    map[string]carrierRule `json:"rules"`
}

func loadCarrierState(path string) (carrierState, error) {
	var data carrierState
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return carrierState{Rules: map[string]carrierRule{}}, nil
	}
	if err != nil || len(b) > 256<<10 || json.Unmarshal(b, &data) != nil || data.Rules == nil || len(data.Rules) > 512 || data.Revision < 1 {
		return data, errors.New("invalid query state")
	}
	return data, nil
}

func carrierLine(l store.LineSummary) (carrierMenu, string) {
	if l.ICCID == "" || l.ID == "" || !l.Capabilities.SendMessage || l.Roaming || l.EmergencyOnly ||
		(l.HomeCountryISO != "" && !strings.EqualFold(l.HomeCountryISO, "CN")) ||
		(l.ServingCountryISO != "" && !strings.EqualFold(l.ServingCountryISO, "CN")) ||
		!(l.RegistrationState == "registered" || l.RegistrationState == "home" || l.RegistrationState == "home-sms-only" || l.RegistrationState == "home-csfb-not-preferred" ||
			(l.RegistrationState == "" && !l.RegistrationStateKnown && (l.State == "registered" || l.State == "connected"))) {
		return carrierMenu{}, ""
	}
	menu := menuForOperator(firstNonEmptyString(l.HomeOperatorCode, l.HomeOperatorName, l.Operator))
	if menu.Number == "" {
		return carrierMenu{}, ""
	}
	for _, value := range []string{l.HomeOperatorName, l.ServingOperatorName, l.ServingOperatorCode, l.Operator} {
		if other := menuForOperator(value); other.Number != "" && other != menu {
			return carrierMenu{}, ""
		}
	}
	return menu, shortIdentity("query:" + l.ID + "\x00" + l.ICCID + "\x00" + menu.Number)
}

func (api *API) liveCarrierLine(ctx context.Context, id string) (store.LineSummary, carrierMenu, string) {
	if api.communications != nil {
		status, err := api.communications.Status(ctx)
		if err == nil && status.Connected {
			for _, line := range status.Lines {
				if line.ID == id {
					menu, binding := carrierLine(line)
					return line, menu, binding
				}
			}
		}
	}
	return store.LineSummary{}, carrierMenu{}, ""
}

func (api *API) carrierQuery(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	user, ok := auth.PrincipalFromContext(r.Context())
	if !ok || !user.IsAdmin() {
		writeError(w, 403, "admin_required", "Administrator required", "")
		return
	}
	id := r.URL.Query().Get("line")
	if id == "" || !slices.Contains(user.AllowedLineIDs, id) {
		writeError(w, 404, "line_not_found", "Line not assigned", "")
		return
	}
	if r.Method != "GET" && r.Method != "PUT" {
		w.Header().Set("Allow", "GET, PUT")
		writeError(w, 405, "method_not_allowed", "GET or PUT required", "")
		return
	}
	dir, ok := api.homeSIMDataDirectory()
	if !ok || !api.hub.initialized() {
		writeError(w, 503, "store_unavailable", "Gateway unavailable", "")
		return
	}
	var in struct {
		Revision int64  `json:"revision"`
		Enabled  bool   `json:"enabled"`
		Binding  string `json:"binding"`
		Query    string `json:"query"`
		Days     int    `json:"days"`
	}
	if r.Method == "PUT" && !decodeJSONBody(w, r, &in) {
		return
	}
	_, menu, binding := api.liveCarrierLine(r.Context(), id)
	api.hub.carrier.Lock()
	defer api.hub.carrier.Unlock()
	path := filepath.Join(dir, "carrier-queries.json")
	state, err := loadCarrierState(path)
	if err != nil {
		writeError(w, 503, "store_unavailable", "Cannot read schedules", "")
		return
	}
	rule, known := state.Rules[id]
	if r.Method == "PUT" {
		if in.Revision != state.Revision || (in.Enabled && (binding == "" || in.Binding != binding)) {
			writeError(w, 409, "revision_conflict", "Check SIM and reload settings", "")
			return
		}
		if in.Enabled {
			if (!known && len(state.Rules) >= 512) || (in.Days != 1 && in.Days != 7) || (in.Query != "usage" && in.Query != "balance") {
				writeError(w, 400, "invalid_argument", "Invalid schedule", "")
				return
			}
			rule.Owner, rule.Binding = user.UserID, binding
			if rule.Result == "unknown" {
				rule.Result = "acknowledged"
			}
			rule.Query, rule.Days = in.Query, in.Days
		}
		// Keep the last reservation on disable/re-enable and schedule changes.
		rule.Enabled = in.Enabled
		if known || in.Enabled {
			state.Rules[id] = rule
			state.Revision++
			if writeHomeSIMJSON(path, state) != nil {
				writeError(w, 503, "save_failed", "Cannot save schedule", "")
				return
			}
		}
	}
	writeJSON(w, 200, map[string]any{"revision": state.Revision, "menu": menu, "binding": binding, "policy": rule.carrierPolicy, "paused": rule.Enabled && (!api.hub.config().Enabled || rule.Binding != binding || rule.Result == "unknown")})
}

func (api *API) watchCarrierQueries(ctx context.Context) {
	timer := time.NewTicker(time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-timer.C:
			limit, stop := context.WithTimeout(ctx, 30*time.Second)
			api.dispatchCarrierQuery(limit, now)
			stop()
		}
	}
}

func (api *API) dispatchCarrierQuery(ctx context.Context, now time.Time) {
	opts := api.hub.config()
	local := opts.local(now)
	if !opts.Enabled || opts.quiet(now) || local.Hour() < 9 || local.Hour() >= 20 || api.cloned() {
		return
	}
	dir, ok := api.homeSIMDataDirectory()
	if !ok {
		return
	}
	path := filepath.Join(dir, "carrier-queries.json")
	// Serialize reservations with edits. A durable uncertain outcome is
	// written FIRST. A crash or a lost response can never replay this slot.
	api.hub.carrier.Lock()
	defer api.hub.carrier.Unlock()
	state, err := loadCarrierState(path)
	if err != nil {
		return
	}
	if len(state.Rules) == 0 {
		return
	}
	cards, readErr := api.simCards()
	if readErr != nil {
		return
	}
	backend := airsimBackend{api: api}
	for id, rule := range state.Rules {
		if !rule.Enabled || rule.Result == "unknown" || rule.Owner == "" || rule.Binding == "" ||
			(rule.Days != 1 && rule.Days != 7) || (rule.Query != "usage" && rule.Query != "balance") ||
			rule.Last < 0 || now.Sub(time.Unix(rule.Last, 0)) < time.Duration(rule.Days)*24*time.Hour {
			continue
		}
		if ctx.Err() != nil {
			return
		}
		if slices.ContainsFunc(cards, func(card hubSIM) bool { return card.ID == "line:"+id && card.silent(local) }) {
			continue
		}
		identity := airsimgw.Identity{PairingID: "carrier-query", UserID: rule.Owner, LineID: id, Peer: "127.0.0.1"}
		if backend.Authorize(ctx, identity) != nil {
			continue
		}
		line, menu, binding := api.liveCarrierLine(ctx, id)
		if binding == "" || binding != rule.Binding {
			continue
		}
		command := menu.Balance
		if rule.Query == "usage" {
			command = menu.Usage
		}
		rule.Last, rule.Result = now.Unix(), "unknown"
		state.Rules[id] = rule
		state.Revision++
		if writeHomeSIMJSON(path, state) != nil {
			return
		}
		// Normal submission, including live account, line and anti-fraud checks.
		if backend.SendMessage(communication.WithExpectedSMSCard(ctx, line.ICCID), identity, menu.Number, command, uuid.NewString()) == nil {
			rule.Result = "submitted"
			state.Rules[id] = rule
			_ = writeHomeSIMJSON(path, state)
		}
		return // at most one automatic SMS across the fleet per minute
	}
}
