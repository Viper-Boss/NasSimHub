package httpapi

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/store"
	"github.com/human-agent65535/modemdeck/internal/webpush"
)

type fakeWebPush struct {
	saved      store.WebPushSubscription
	found      bool
	removed    auth.SessionTokenDigest
	saveErr    error
	testResult string
	testErr    error
}

func (*fakeWebPush) PublicKey() string { return "public-key" }
func (fake *fakeWebPush) Subscription(context.Context, auth.SessionTokenDigest) (store.WebPushSubscription, bool, error) {
	return fake.saved, fake.found, nil
}
func (fake *fakeWebPush) Subscribe(_ context.Context, subscription store.WebPushSubscription) error {
	if fake.saveErr == nil {
		fake.saved, fake.found = subscription, true
	}
	return fake.saveErr
}
func (fake *fakeWebPush) Unsubscribe(_ context.Context, session auth.SessionTokenDigest) error {
	fake.removed = session
	return nil
}
func (fake *fakeWebPush) SendTest(context.Context, auth.SessionTokenDigest) (string, error) {
	return fake.testResult, fake.testErr
}

func TestWebPushBelongsToTheAskingBrowser(t *testing.T) {
	t.Parallel()
	authenticator, session, csrf := newAPIUserAuthenticator(t)
	service := &fakeWebPush{testResult: "accepted"}
	api, err := New(&fakeRepository{}, Options{
		Authenticator: authenticator, WebPush: service, disableLicenseEnforcement: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	const path = "/api/v1/account/web-push"
	call := func(method, path, body, csrf string) *httptest.ResponseRecorder {
		request := authorizedAPIRequest(method, path, bytes.NewReader([]byte(body)), session, csrf)
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		api.ServeHTTP(response, request)
		return response
	}
	digest, err := auth.DigestSessionToken(auth.SessionToken(session))
	if err != nil {
		t.Fatal(err)
	}

	anonymous := httptest.NewRecorder()
	api.ServeHTTP(anonymous, httptest.NewRequest(http.MethodGet, path, nil))
	assertAPIError(t, anonymous, http.StatusUnauthorized, "authentication_required")

	if got := call(http.MethodGet, path, "", ""); got.Code != http.StatusOK ||
		!strings.Contains(got.Body.String(), `"public_key":"public-key"`) ||
		!strings.Contains(got.Body.String(), `"subscribed":false`) {
		t.Fatalf("status = %d %s", got.Code, got.Body)
	}
	const body = `{"endpoint":"https://push.example/a","p256dh":"k","auth":"s","show_content":true,"language":"zh-CN","quiet_from":23,"quiet_to":7,"time_zone":"Asia/Shanghai"}`
	assertAPIError(t, call(http.MethodPut, path, body, ""), http.StatusForbidden, "csrf_failed")
	if got := call(http.MethodPut, path, body, csrf); got.Code != http.StatusNoContent {
		t.Fatalf("save = %d %s", got.Code, got.Body)
	}
	if service.saved.SessionDigest != digest || service.saved.Language != "zh" || !service.saved.ShowContent ||
		service.saved.QuietFrom != 23 || service.saved.QuietTo != 7 {
		t.Fatalf("saved = %+v", service.saved)
	}
	if got := call(http.MethodGet, path, "", ""); strings.Contains(got.Body.String(), "push.example") {
		t.Fatalf("the browser address was returned: %s", got.Body)
	}
	if got := call(http.MethodPost, path+"/test", "", csrf); got.Code != http.StatusOK ||
		!strings.Contains(got.Body.String(), `"result":"accepted"`) {
		t.Fatalf("test = %d %s", got.Code, got.Body)
	}
	service.testErr = webpush.ErrTestTooSoon
	assertAPIError(t, call(http.MethodPost, path+"/test", "", csrf), http.StatusTooManyRequests, "web_push_test_too_soon")
	service.testErr = webpush.ErrNotSubscribed
	assertAPIError(t, call(http.MethodPost, path+"/test", "", csrf), http.StatusConflict, "web_push_not_subscribed")
	service.saveErr = webpush.ErrInvalidSubscription
	assertAPIError(t, call(http.MethodPut, path, body, csrf), http.StatusUnprocessableEntity, "web_push_unsupported")
	service.saveErr = store.ErrWebPushSessionEnded
	assertAPIError(t, call(http.MethodPut, path, body, csrf), http.StatusUnauthorized, "authentication_required")
	if got := call(http.MethodDelete, path, "", csrf); got.Code != http.StatusNoContent || service.removed != digest {
		t.Fatalf("delete = %d, %v", got.Code, service.removed)
	}
	assertAPIError(t, call(http.MethodPost, path, "", csrf), http.StatusMethodNotAllowed, "method_not_allowed")
}

func TestWebPushIsReportedUnavailable(t *testing.T) {
	t.Parallel()
	authenticator, session, csrf := newAPIUserAuthenticator(t)
	api, err := New(&fakeRepository{}, Options{Authenticator: authenticator, disableLicenseEnforcement: true})
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	api.ServeHTTP(response, authorizedAPIRequest(http.MethodGet, "/api/v1/account/web-push", nil, session, csrf))
	assertAPIError(t, response, http.StatusServiceUnavailable, "web_push_unavailable")
}
