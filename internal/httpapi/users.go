package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/mobilepairing"
	"github.com/human-agent65535/modemdeck/internal/store"
)

type userRepository interface {
	Users(context.Context) ([]store.User, error)
	CreateMember(context.Context, store.CreateMemberInput) (store.User, error)
	UpdateMember(context.Context, string, store.UpdateMemberInput) (store.User, error)
	SetMemberPassword(context.Context, string, string) error
	RevokeAllIOSPairingCredentials(
		context.Context,
		string,
	) ([]mobilepairing.TokenDigest, error)
	SetProfileContact(context.Context, string) error
}

type createMemberRequest struct {
	LinePermissions   map[string]int `json:"line_permissions,omitempty"`
	Username          string         `json:"username"`
	Password          string         `json:"password"`
	IOSPairingEnabled bool           `json:"ios_pairing_enabled"`
	LineIDs           []string       `json:"line_ids"`
}

type updateMemberRequest struct {
	LinePermissions   map[string]int `json:"line_permissions,omitempty"`
	Username          string         `json:"username"`
	Password          string         `json:"password,omitempty"`
	Enabled           bool           `json:"enabled"`
	IOSPairingEnabled bool           `json:"ios_pairing_enabled"`
	LineIDs           []string       `json:"line_ids"`
	Revision          int64          `json:"revision"`
}

type setMemberPasswordRequest struct {
	Password string `json:"password"`
}

type profileContactRequest struct {
	ContactID string `json:"contact_id"`
}

type usersResponse struct {
	Users []store.User `json:"users"`
}

type userResponse struct {
	User store.User `json:"user"`
}

func (api *API) usersCollection(response http.ResponseWriter, request *http.Request) {
	if !api.requireAdmin(response, request) {
		return
	}
	repository, ok := api.repository.(userRepository)
	if !ok {
		writeError(response, http.StatusServiceUnavailable, "users_unavailable", "User management is unavailable", "")
		return
	}
	switch request.Method {
	case http.MethodGet:
		users, err := repository.Users(request.Context())
		if err != nil {
			api.writeInternalError(response, request, "list users", err)
			return
		}
		writeJSON(response, http.StatusOK, usersResponse{Users: users})
	case http.MethodPost:
		var input createMemberRequest
		if !decodeJSONBody(response, request, &input) {
			return
		}
		input.Username = strings.TrimSpace(input.Username)
		if !validMemberUsername(input.Username) {
			writeError(response, http.StatusUnprocessableEntity, "username_invalid", "Enter a valid username", "username")
			return
		}
		if err := auth.ValidateNewPassword(input.Password); err != nil {
			writePasswordValidationError(response, err, "password")
			return
		}
		passwordHash, err := auth.HashPassword(input.Password)
		if err != nil {
			api.writeInternalError(response, request, "hash member password", err)
			return
		}
		user, err := repository.CreateMember(request.Context(), store.CreateMemberInput{
			LinePermissions:   input.LinePermissions,
			Username:          input.Username,
			PasswordHash:      passwordHash,
			IOSPairingEnabled: input.IOSPairingEnabled,
			LineIDs:           input.LineIDs,
		})
		if err != nil {
			api.writeUserError(response, request, "create member", err)
			return
		}
		api.notifyTelegramAccessChanged()
		writeJSON(response, http.StatusCreated, userResponse{User: user})
	default:
		response.Header().Set("Allow", http.MethodGet+", "+http.MethodPost)
		writeError(response, http.StatusMethodNotAllowed, "method_not_allowed", "Only GET and POST are supported", "")
	}
}

func (api *API) userResource(
	response http.ResponseWriter,
	request *http.Request,
	userID, action string,
) {
	if !api.requireAdmin(response, request) {
		return
	}
	repository, ok := api.repository.(userRepository)
	if !ok {
		writeError(response, http.StatusServiceUnavailable, "users_unavailable", "User management is unavailable", "")
		return
	}
	if action == "password" {
		if request.Method != http.MethodPut {
			response.Header().Set("Allow", http.MethodPut)
			writeError(response, http.StatusMethodNotAllowed, "method_not_allowed", "Only PUT is supported", "")
			return
		}
		var input setMemberPasswordRequest
		if !decodeJSONBody(response, request, &input) {
			return
		}
		if err := auth.ValidateNewPassword(input.Password); err != nil {
			writePasswordValidationError(response, err, "password")
			return
		}
		passwordHash, err := auth.HashPassword(input.Password)
		if err != nil {
			api.writeInternalError(response, request, "hash member password", err)
			return
		}
		if err := repository.SetMemberPassword(request.Context(), userID, passwordHash); err != nil {
			api.writeUserError(response, request, "set member password", err)
			return
		}
		if err := api.revokeCallSubject(request.Context(), userID); err != nil {
			api.logger.Error(
				"end user calls after administrator password reset",
				"user_id",
				userID,
				"error",
				err,
			)
		}
		api.publishDurableChange()
		response.Header().Set("Cache-Control", "no-store")
		response.WriteHeader(http.StatusNoContent)
		return
	}
	if action == "ios-pairing" {
		if request.Method != http.MethodDelete {
			response.Header().Set("Allow", http.MethodDelete)
			writeError(response, http.StatusMethodNotAllowed, "method_not_allowed", "Only DELETE is supported", "")
			return
		}
		digests, err := repository.RevokeAllIOSPairingCredentials(
			request.Context(),
			userID,
		)
		if err != nil {
			api.writeMobilePairingError(
				response,
				request,
				"revoke user iOS pairing",
				err,
			)
			return
		}
		for _, digest := range digests {
			api.endRevokedIOSSessionCall(request.Context(), digest)
		}
		response.Header().Set("Cache-Control", "no-store")
		response.WriteHeader(http.StatusNoContent)
		return
	}
	if action != "" || request.Method != http.MethodPut {
		response.Header().Set("Allow", http.MethodPut)
		writeError(response, http.StatusMethodNotAllowed, "method_not_allowed", "Only PUT is supported", "")
		return
	}
	var input updateMemberRequest
	if !decodeJSONBody(response, request, &input) {
		return
	}
	input.Username = strings.TrimSpace(input.Username)
	if !validMemberUsername(input.Username) {
		writeError(response, http.StatusUnprocessableEntity, "username_invalid", "Enter a valid username", "username")
		return
	}
	passwordHash := ""
	if input.Password != "" {
		if err := auth.ValidateNewPassword(input.Password); err != nil {
			writePasswordValidationError(response, err, "password")
			return
		}
		var err error
		passwordHash, err = auth.HashPassword(input.Password)
		if err != nil {
			api.writeInternalError(response, request, "hash member password", err)
			return
		}
	}
	user, err := repository.UpdateMember(request.Context(), userID, store.UpdateMemberInput{
		LinePermissions:   input.LinePermissions,
		Username:          input.Username,
		PasswordHash:      passwordHash,
		Enabled:           input.Enabled,
		IOSPairingEnabled: input.IOSPairingEnabled,
		LineIDs:           input.LineIDs,
		Revision:          input.Revision,
	})
	if err != nil {
		api.writeUserError(response, request, "update member", err)
		return
	}
	api.memberAccessRevision.Add(1)
	if user.Role == auth.RoleMember && (!input.Enabled || passwordHash != "" || user.RevokeCalls) {
		if err := api.revokeCallSubject(request.Context(), userID); err != nil {
			api.logger.Error(
				"end calls after user credential revocation",
				"user_id",
				userID,
				"error",
				err,
			)
		}
	}
	api.notifyTelegramAccessChanged()
	api.publishDurableChange()
	writeJSON(response, http.StatusOK, userResponse{User: user})
}

func (api *API) accountContact(response http.ResponseWriter, request *http.Request) {
	if request.Method != http.MethodPut {
		response.Header().Set("Allow", http.MethodPut)
		writeError(response, http.StatusMethodNotAllowed, "method_not_allowed", "Only PUT is supported", "")
		return
	}
	repository, ok := api.repository.(userRepository)
	if !ok {
		writeError(response, http.StatusServiceUnavailable, "users_unavailable", "Account profiles are unavailable", "")
		return
	}
	var input profileContactRequest
	if !decodeJSONBody(response, request, &input) {
		return
	}
	if err := repository.SetProfileContact(request.Context(), strings.TrimSpace(input.ContactID)); err != nil {
		switch {
		case errors.Is(err, store.ErrContactNotFound):
			writeError(response, http.StatusNotFound, "contact_not_found", "Contact was not found", "contact_id")
		default:
			api.writeInternalError(response, request, "set account contact", err)
		}
		return
	}
	api.publishDurableChange()
	response.Header().Set("Cache-Control", "no-store")
	response.WriteHeader(http.StatusNoContent)
}

func (api *API) requireAdmin(response http.ResponseWriter, request *http.Request) bool {
	principal, exists := auth.PrincipalFromContext(request.Context())
	if !exists {
		return true
	}
	if principal.IsAdmin() {
		return true
	}
	writeError(response, http.StatusForbidden, "admin_required", "Administrator access is required", "")
	return false
}

func (api *API) notifyTelegramAccessChanged() {
	if api.telegram != nil {
		api.telegram.NotifyAccessChanged()
	}
}

func (api *API) writeUserError(
	response http.ResponseWriter,
	request *http.Request,
	operation string,
	err error,
) {
	switch {
	case errors.Is(err, store.ErrUserNotFound):
		writeError(response, http.StatusNotFound, "user_not_found", "User was not found", "")
	case errors.Is(err, store.ErrUserRevisionConflict):
		writeError(response, http.StatusConflict, "revision_conflict", "User changed since it was loaded", "revision")
	case errors.Is(err, store.ErrUsernameConflict):
		writeError(response, http.StatusConflict, "username_conflict", "Username is already in use", "username")
	case errors.Is(err, store.ErrUserValidation):
		writeError(response, http.StatusBadRequest, "invalid_user", "User data is invalid", "")
	default:
		api.writeInternalError(response, request, operation, err)
	}
}

func validMemberUsername(username string) bool {
	return username != "" &&
		utf8.RuneCountInString(username) <= maxUsernameRunes &&
		!strings.ContainsAny(username, "\x00\r\n")
}

func writePasswordValidationError(
	response http.ResponseWriter,
	err error,
	field string,
) {
	switch {
	case errors.Is(err, auth.ErrPasswordTooShort):
		writeError(response, http.StatusUnprocessableEntity, "password_too_short", "Password must contain at least 8 characters", field)
	case errors.Is(err, auth.ErrPasswordTooLong):
		writeError(response, http.StatusUnprocessableEntity, "password_too_long", "Password cannot exceed 1024 bytes", field)
	default:
		writeError(response, http.StatusUnprocessableEntity, "password_invalid", "Password contains unsupported characters", field)
	}
}

func userResourcePath(path string) (userID, action string, ok bool) {
	const prefix = "/api/v1/users/"
	if !strings.HasPrefix(path, prefix) {
		return "", "", false
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(path, prefix), "/"), "/")
	if len(parts) == 0 || len(parts) > 2 || parts[0] == "" ||
		len(parts[0]) > maxIdentifierLength {
		return "", "", false
	}
	if len(parts) == 2 {
		if parts[1] != "password" && parts[1] != "ios-pairing" {
			return "", "", false
		}
		action = parts[1]
	}
	return parts[0], action, true
}

func adminOnlyAPIPath(path, method string) bool {
	if path == "/api/v1/security/member-access" {
		return true
	}
	if path == "/api/v1/settings/sip" {
		return true
	}
	if path == "/api/v1/settings/rustsimhub-bluetooth" || strings.HasPrefix(path, "/api/v1/settings/rustsimhub-bluetooth/") {
		return true
	}
	if path == "/api/v1/nodes" || strings.HasPrefix(path, "/api/v1/nodes/") {
		return true
	}
	if path == "/api/v1/security/trust" || strings.HasPrefix(path, "/api/v1/security/trust/") ||
		path == "/api/v1/security/journal" || strings.HasPrefix(path, "/api/v1/security/journal/") {
		return true
	}
	// The F50 is a second device reached over its own HTTP backend. It is not
	// a line: it has no line_id, so no member's line assignment can describe
	// who may use it, and these routes had no check at all -- any signed-in
	// account, including one assigned no lines, could read every SMS on the
	// device and send from it. A resource outside line scoping follows the
	// administrator (the rule canAccessLine applies to a line-less proxy), and
	// the settings page that drives these routes is already administrator
	// only.
	if strings.HasPrefix(path, "/api/v1/homesim/f50/") {
		return true
	}
	// nMobile chat runs on the gateway's single NKN identity: inbound
	// messages arrive for the gateway, not for an account, and anything sent
	// goes out as the gateway. There is no owner to scope by, so the history,
	// sending, clearing and peer notes belong to the administrator. Members
	// could previously read every message and clear the whole history
	// (review P1-6, audit A-11).
	if strings.HasPrefix(path, "/api/v1/nkn/chat/") {
		return true
	}
	if path == "/api/v1/about" ||
		path == "/api/v1/external-access/status" ||
		path == "/api/v1/external-access/refresh" ||
		path == "/api/v1/external-access/origin-tls" ||
		strings.HasPrefix(path, "/api/v1/updates/") {
		return true
	}
	if path == "/api/v1/network" ||
		strings.HasPrefix(path, "/api/v1/proxies") ||
		path == "/api/v1/settings/lines" ||
		path == "/api/v1/settings/system" ||
		path == "/api/v1/settings/recording" ||
		path == "/api/v1/settings/telegram" ||
		strings.HasPrefix(path, "/api/v1/settings/telegram/") ||
		strings.HasPrefix(path, "/api/v1/lines/") {
		return false
	}
	if path == "/api/v1/devices" {
		return method != http.MethodGet &&
			method != http.MethodHead &&
			method != http.MethodOptions
	}
	if strings.HasPrefix(path, "/api/v1/devices/") {
		if _, ok := deviceConfigurationResourceID(path); ok {
			return false
		}
		if _, _, ok := networkSelectionResource(path); ok {
			return false
		}
		if _, _, ok := lineServiceResource(path); ok {
			return false
		}
		return true
	}
	for _, prefix := range []string{
		"/api/v1/diagnostics",
		"/api/v1/settings/",
	} {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}
