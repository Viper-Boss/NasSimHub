// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"net/http"
	"slices"

	"github.com/human-agent65535/modemdeck/internal/auth"
)

// Negotiation advertises protocol support, not SIM registration, a connected
// relay, or authority to bypass any operation's own authorization checks.
func (api *API) clientCapabilities(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		writeError(w, 401, "unauthorized", "Sign in first", "")
		return
	}
	q := r.URL.Query()
	if versions, exists := q["api"]; exists && (len(versions) != 1 || versions[0] != "1") {
		writeError(w, 406, "unsupported_api", "Supported API major: 1", "api")
		return
	}
	features := []string{"runtime-sse", "sms-sse", "line-permissions", "daily", "followups"}
	if p.IsAdmin() && api.direct != nil {
		features = append(features, "nas-direct")
	}
	if p.IsAdmin() {
		features = append(features, "nmobile")
	}
	if p.IOSPairingEnabled && !isMobileRequest(r) {
		features = append(features, "mobile-enrollment")
	}
	if api.recordings != nil {
		features = append(features, "recordings")
	}
	if api.communications != nil {
		features = append(features, "call-control")
	}
	lines := map[string]int{}
	for _, id := range p.AllowedLineIDs {
		mask := 0
		for _, flag := range []int{auth.SMS, auth.Calls, auth.Recordings, auth.Manage} {
			if p.Allows(id, flag) {
				mask |= flag
			}
		}
		lines[id] = mask
	}
	required := q["require"]
	if len(required) > 24 {
		writeError(w, 400, "invalid_argument", "Too many capabilities", "require")
		return
	}
	for _, key := range required {
		if !slices.Contains(features, key) {
			writeError(w, 406, "unsupported_feature", "A required feature is unavailable", "require")
			return
		}
	}
	writeJSON(w, 200, map[string]any{
		"api": 1, "revision": 1, "server_version": api.applicationVersion,
		"features": features, "line_permissions": lines,
		"transport": map[string]any{"events": "sse", "call_media": "webrtc", "nkn_http_tunnel": false},
		"routes":    map[string]string{"bootstrap": "/api/v1/bootstrap", "runtime": "/api/v1/runtime/events", "messages": "/api/v1/messages/events"},
	})
}
