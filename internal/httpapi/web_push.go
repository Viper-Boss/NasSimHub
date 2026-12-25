package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/store"
	"github.com/human-agent65535/modemdeck/internal/webpush"
)

// WebPushService delivers notifications to browsers that are closed.
type WebPushService interface {
	PublicKey() string
	Subscription(context.Context, auth.SessionTokenDigest) (store.WebPushSubscription, bool, error)
	Subscribe(context.Context, store.WebPushSubscription) error
	Unsubscribe(context.Context, auth.SessionTokenDigest) error
	SendTest(context.Context, auth.SessionTokenDigest) (string, error)
}

type webPushStatusResponse struct {
	PublicKey   string `json:"public_key"`
	Subscribed  bool   `json:"subscribed"`
	ShowContent bool   `json:"show_content"`
}

type webPushSubscriptionRequest struct {
	Endpoint    string `json:"endpoint"`
	P256DH      string `json:"p256dh"`
	Auth        string `json:"auth"`
	ShowContent bool   `json:"show_content"`
	Language    string `json:"language"`
	QuietFrom   int    `json:"quiet_from"`
	QuietTo     int    `json:"quiet_to"`
	TimeZone    string `json:"time_zone"`
}

// accountWebPush manages the subscription of the browser that is asking, and
// only that one: the session cookie is the only way to name a subscription.
func (api *API) accountWebPush(response http.ResponseWriter, request *http.Request) {
	session, ok := api.webPushSession(response, request)
	if !ok {
		return
	}
	switch request.Method {
	case http.MethodGet:
		subscription, found, err := api.webPush.Subscription(request.Context(), session)
		if err != nil {
			api.writeInternalError(response, request, "read Web Push subscription", err)
			return
		}
		writeJSON(response, http.StatusOK, webPushStatusResponse{
			PublicKey:   api.webPush.PublicKey(),
			Subscribed:  found,
			ShowContent: subscription.ShowContent,
		})
	case http.MethodPut:
		var input webPushSubscriptionRequest
		if !decodeJSONBody(response, request, &input) {
			return
		}
		language := "en"
		if strings.HasPrefix(input.Language, "zh") {
			language = "zh"
		}
		err := api.webPush.Subscribe(request.Context(), store.WebPushSubscription{
			SessionDigest: session,
			Endpoint:      input.Endpoint,
			P256DH:        input.P256DH,
			AuthSecret:    input.Auth,
			ShowContent:   input.ShowContent,
			Language:      language,
			QuietFrom:     input.QuietFrom,
			QuietTo:       input.QuietTo,
			TimeZone:      input.TimeZone,
		})
		switch {
		case errors.Is(err, webpush.ErrInvalidSubscription):
			writeError(response, http.StatusUnprocessableEntity, "web_push_unsupported",
				"This browser's push service is not supported", "")
		case errors.Is(err, store.ErrWebPushSessionEnded):
			writeError(response, http.StatusUnauthorized, "authentication_required", "Authentication is required", "")
		case err != nil:
			api.writeInternalError(response, request, "save Web Push subscription", err)
		default:
			response.WriteHeader(http.StatusNoContent)
		}
	case http.MethodDelete:
		if err := api.webPush.Unsubscribe(request.Context(), session); err != nil {
			api.writeInternalError(response, request, "remove Web Push subscription", err)
			return
		}
		response.WriteHeader(http.StatusNoContent)
	default:
		response.Header().Set("Allow", "GET, PUT, DELETE")
		writeError(response, http.StatusMethodNotAllowed, "method_not_allowed", "Only GET, PUT, and DELETE are supported", "")
	}
}

func (api *API) testAccountWebPush(response http.ResponseWriter, request *http.Request) {
	session, ok := api.webPushSession(response, request)
	if !ok {
		return
	}
	result, err := api.webPush.SendTest(request.Context(), session)
	switch {
	case errors.Is(err, webpush.ErrNotSubscribed):
		writeError(response, http.StatusConflict, "web_push_not_subscribed", "Background notifications are off in this browser", "")
	case errors.Is(err, webpush.ErrTestTooSoon):
		writeError(response, http.StatusTooManyRequests, "web_push_test_too_soon", "Wait a few seconds before testing again", "")
	case err != nil:
		api.writeInternalError(response, request, "send Web Push test", err)
	default:
		writeJSON(response, http.StatusOK, map[string]string{"result": result})
	}
}

func (api *API) webPushSession(
	response http.ResponseWriter,
	request *http.Request,
) (auth.SessionTokenDigest, bool) {
	if api.webPush == nil {
		writeError(response, http.StatusServiceUnavailable, "web_push_unavailable", "Background notifications are unavailable", "")
		return auth.SessionTokenDigest{}, false
	}
	// The iPhone app authenticates with its own credential and has its own
	// push channel; a cookie it happens to carry is not what let it in.
	_, mobile := mobileAuthenticationFromContext(request.Context())
	_, internal := airsimInternalFromContext(request.Context())
	cookie, err := request.Cookie(sessionCookieName)
	if mobile || internal || err != nil {
		writeError(response, http.StatusForbidden, "web_session_required", "Background notifications belong to a browser session", "")
		return auth.SessionTokenDigest{}, false
	}
	digest, err := auth.DigestSessionToken(auth.SessionToken(cookie.Value))
	if err != nil {
		writeError(response, http.StatusUnauthorized, "authentication_required", "Authentication is required", "")
		return auth.SessionTokenDigest{}, false
	}
	return digest, true
}
