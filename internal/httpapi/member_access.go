// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"github.com/human-agent65535/modemdeck/internal/auth"
	"net/http"
	"strings"
)

// Narrow the same principal used by handlers, SQL and communication services.
// Mixed feeds (daily, followups, stats, runtime) narrow each source separately.
func routePermission(path, method string) int {
	if _, ok := parseRecordingResource(path); ok {
		return auth.Recordings
	}
	switch {
	case strings.HasPrefix(path, "/api/v1/messages"):
		return auth.SMS
	case strings.HasPrefix(path, "/api/v1/calls"), path == "/api/v1/dial-rules":
		return auth.Calls
	case strings.HasPrefix(path, "/api/v1/recordings"), path == "/api/v1/voicemail":
		return auth.Recordings
	case path == "/api/v1/settings/recording":
		if method == "GET" {
			return auth.Recordings
		}
		return auth.Recordings | auth.Manage
	case strings.HasPrefix(path, "/api/v1/lines/"), strings.HasPrefix(path, "/api/v1/devices/"), strings.HasPrefix(path, "/api/v1/proxies"), path == "/api/v1/network", strings.HasPrefix(path, "/api/v1/settings/telegram"), path == "/api/v1/settings/system", path == "/api/v1/settings/lines":
		return auth.Manage
	}
	return 0
}

func restrictMember(w http.ResponseWriter, r *http.Request) bool {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok || p.IsAdmin() || len(p.LinePermissions) == 0 {
		return true
	}
	required := routePermission(r.URL.Path, r.Method)
	if required == 0 {
		return true
	}
	scoped := p.For(required)
	// Options affecting the whole account cannot be limited by line in SQL.
	global := strings.HasPrefix(r.URL.Path, "/api/v1/settings/") || strings.HasPrefix(r.URL.Path, "/api/v1/proxies")
	if (global && len(scoped.AllowedLineIDs) != len(p.AllowedLineIDs)) || (len(scoped.AllowedLineIDs) == 0 && r.Method != "GET") {
		writeError(w, http.StatusForbidden, "permission_denied", "Permission denied", "")
		return false
	}
	*r = *r.WithContext(auth.ContextWithPrincipal(r.Context(), scoped))
	return true
}

func permits(ctx context.Context, line string, mask int) bool {
	p, ok := auth.PrincipalFromContext(ctx)
	return !ok || p.Allows(line, mask)
}

func (api *API) canRecordCall(ctx context.Context, id string) bool {
	p, ok := auth.PrincipalFromContext(ctx)
	if !ok || p.IsAdmin() || len(p.LinePermissions) == 0 {
		return true
	}
	source, ok := api.repository.(callLineRepository)
	if !ok {
		return false
	}
	line, err := source.CallLineID(ctx, id)
	return err == nil && p.Allows(line, auth.Recordings)
}
