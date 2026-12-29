// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/store"
	"net/http"
	"strings"
	"time"
)

type memberAuditStore interface {
	RecordMemberAccess(context.Context, store.MemberAccessEvent) error
	MemberAccessEvents(context.Context) ([]store.MemberAccessEvent, error)
	RevokeMemberAccess(context.Context, string) error
	UserSessions(context.Context, string) ([]auth.UserSessionRecord, error)
	Users(context.Context) ([]store.User, error)
}

func (api *API) auditMember(r *http.Request, actor, operation string, status int) {
	repo, ok := api.repository.(memberAuditStore)
	if !ok {
		return
	}
	client := "web"
	if _, mobile := mobileAuthenticationFromContext(r.Context()); mobile {
		client = "mobile"
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 2*time.Second)
	defer cancel()
	if err := repo.RecordMemberAccess(ctx, store.MemberAccessEvent{Actor: actor, Operation: operation, Status: status, Client: client}); err != nil && api.logger != nil {
		api.logger.Warn("member audit unavailable")
	}
}

type memberAuditResponse struct {
	http.ResponseWriter
	status int
}

func (w *memberAuditResponse) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}
func (w *memberAuditResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func memberAuditOperation(r *http.Request) string {
	path := r.URL.Path
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		if resource, ok := parseRecordingResource(path); ok && resource.Kind == recordingResourceDownload {
			return "recording_read"
		}
		return ""
	}
	if r.Method == http.MethodOptions || strings.Contains(path, "/media/") {
		return ""
	}
	switch {
	case path == "/api/v1/security/member-access":
		return "session_revoke"
	case strings.HasPrefix(path, "/api/v1/users"):
		return "member_update"
	case strings.HasPrefix(path, "/api/v1/account/sessions"):
		return "session_revoke"
	case path == "/api/v1/account/password":
		return "password_change"
	case strings.HasPrefix(path, "/api/v1/settings/"), strings.HasPrefix(path, "/api/v1/nodes/"), strings.HasPrefix(path, "/api/v1/security/"):
		return "management"
	case path == "/api/v1/messages" || path == "/api/v1/messages/scheduled":
		return "sms"
	case strings.HasPrefix(path, "/api/v1/recordings"):
		return "recording"
	case strings.HasPrefix(path, "/api/v1/calls"):
		if _, ok := parseRecordingResource(path); ok {
			return "recording"
		}
		return "call"
	}
	return ""
}

type sessionSummary struct {
	UserID   string `json:"user_id"`
	Web      int    `json:"web"`
	Mobile   int    `json:"mobile"`
	Pending  bool   `json:"pending"`
	LastSeen int64  `json:"last_seen,omitempty"`
}

func (api *API) memberAccess(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !api.requireAdmin(w, r) {
		return
	}
	repo, ok := api.repository.(memberAuditStore)
	clock, available := api.authenticator.(interface {
		SessionExpiresAt(time.Time, time.Time) time.Time
	})
	unavailable := func() { writeError(w, 503, "unavailable", "Member access unavailable", "") }
	if !ok || !available {
		unavailable()
		return
	}
	ctx := r.Context()
	switch r.Method {
	case "POST":
		var in struct {
			UserID  string `json:"user_id"`
			Confirm bool   `json:"confirm"`
		}
		if !decodeJSONBody(w, r, &in) {
			return
		}
		if !in.Confirm || in.UserID == "" {
			writeError(w, 400, "invalid_argument", "Confirmation required", "")
			return
		}
		if err := repo.RevokeMemberAccess(ctx, in.UserID); err != nil {
			if err == store.ErrUserNotFound {
				writeError(w, 404, "user_not_found", "Member not found", "")
				return
			}
			unavailable()
			return
		}
		if err := api.revokeCallSubject(ctx, in.UserID); err != nil {
			api.logger.Warn("could not close revoked member calls")
		}
		api.publishDurableChange()
		writeJSON(w, 200, map[string]bool{"revoked": true})
	case "GET":
		events, err := repo.MemberAccessEvents(ctx)
		if err != nil {
			unavailable()
			return
		}
		users, err := repo.Users(ctx)
		if err != nil {
			unavailable()
			return
		}
		summaries := []sessionSummary{}
		for _, user := range users {
			sessions, err := repo.UserSessions(ctx, user.ID)
			if err != nil {
				unavailable()
				return
			}
			summary := sessionSummary{UserID: user.ID, Mobile: user.IOSPairingDeviceCount, Pending: user.IOSPairingPending}
			for _, session := range sessions {
				if !time.Now().Before(clock.SessionExpiresAt(session.CreatedAt, session.LastSeenAt)) {
					continue
				}
				summary.Web++
				summary.LastSeen = max(summary.LastSeen, session.LastSeenAt.UnixMilli(), session.CreatedAt.UnixMilli())
			}
			summaries = append(summaries, summary)
		}
		writeJSON(w, 200, map[string]any{"events": events, "sessions": summaries})
	default:
		w.Header().Set("Allow", "GET, POST")
		writeError(w, 405, "method_not_allowed", "GET or POST required", "")
	}
}
