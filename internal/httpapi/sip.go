package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/siphub"
)

// NewSIPGateway reuses the scoped call backend used by the mobile gateway.
// Its command handlers enforce current account rights, anti-fraud checks,
// call leases and exclusive PCM ownership for physical phones as well.
func (api *API) NewSIPGateway(config siphub.Configuration, url, user, password string) (*siphub.Gateway, error) {
	return siphub.New(config, airsimBackend{api: api}, url, user, password, api.logger.With("component", "sip"))
}

// StartManagedSIP is invoked during startup, before accepting HTTP requests.
func (api *API) StartManagedSIP(ctx context.Context, directory string, initial siphub.Configuration, url, user, password string) error {
	manager, err := siphub.NewManager(directory, initial, airsimBackend{api: api}, url, user, password, api.logger.With("component", "sip"))
	if err != nil {
		return err
	}
	api.sipManager = manager
	manager.Start(ctx)
	return nil
}

func (api *API) CloseManagedSIP() {
	if api.sipManager != nil {
		api.sipManager.Close()
	}
}

func (api *API) sipSettings(response http.ResponseWriter, request *http.Request) {
	response.Header().Set("Cache-Control", "no-store")
	switch request.Method {
	case http.MethodGet:
		if api.sipManager == nil {
			writeJSON(response, http.StatusOK, map[string]any{"available": false})
			return
		}
		writeJSON(response, http.StatusOK, map[string]any{"available": true, "status": api.sipManager.Snapshot(request.Context())})
	case http.MethodPost:
		var input struct {
			Route siphub.LineRoute `json:"route"`
			When  string           `json:"when"`
		}
		if !decodeJSONBody(response, request, &input) {
			return
		}
		principal, ok := auth.PrincipalFromContext(request.Context())
		if !ok || principal.Role != auth.RoleAdmin || !slices.Contains(principal.AllowedLineIDs, input.Route.LineID) {
			writeError(response, http.StatusForbidden, "line_not_assigned", "SIP owner must be assigned the selected SIM", "")
			return
		}
		if !api.requireLineAccess(response, request, input.Route.LineID) {
			return
		}
		preview, err := siphub.PreviewRoute(input.Route, input.When)
		if err != nil {
			writeError(response, http.StatusBadRequest, "invalid_sip_configuration", "Invalid route, schedule or local time", "")
			return
		}
		writeJSON(response, http.StatusOK, preview)
	case http.MethodPut:
		if api.sipManager == nil {
			writeError(response, http.StatusServiceUnavailable, "sip_not_configured", "SIP service is not configured on this host", "")
			return
		}
		var input struct {
			Revision      string               `json:"revision"`
			Configuration siphub.Configuration `json:"configuration"`
		}
		if !decodeJSONBodyWithLimit(response, request, &input, 256<<10) {
			return
		}
		principal, ok := auth.PrincipalFromContext(request.Context())
		if !ok || principal.Role != auth.RoleAdmin {
			writeError(response, http.StatusForbidden, "admin_required", "Administrator required", "")
			return
		}
		input.Configuration.AdministratorID = principal.UserID
		for _, route := range input.Configuration.Lines {
			if !slices.Contains(principal.AllowedLineIDs, route.LineID) {
				writeError(response, http.StatusForbidden, "line_not_assigned", "SIP owner must be assigned every configured SIM", "")
				return
			}
			if !api.requireLineAccess(response, request, route.LineID) {
				return
			}
		}
		issued, err := api.sipManager.Apply(request.Context(), input.Revision, input.Configuration)
		switch {
		case errors.Is(err, siphub.ErrInvalidConfig):
			writeError(response, http.StatusBadRequest, "invalid_sip_configuration", err.Error(), "")
		case errors.Is(err, siphub.ErrSettingsBusy), errors.Is(err, siphub.ErrSettingsStale):
			writeError(response, http.StatusConflict, "sip_configuration_conflict", err.Error(), "")
		case err != nil:
			api.logger.Warn("SIP configuration application failed", "error", err)
			writeError(response, http.StatusServiceUnavailable, "sip_apply_failed", "Asterisk did not accept the SIP configuration", "")
		default:
			writeJSON(response, http.StatusOK, map[string]any{"available": true, "status": api.sipManager.Snapshot(request.Context()), "issued_passwords": issued})
		}
	default:
		response.Header().Set("Allow", "GET, POST, PUT")
		writeError(response, http.StatusMethodNotAllowed, "method_not_allowed", "Only GET, POST and PUT are supported", "")
	}
}
