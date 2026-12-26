package httpapi

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	nkn "github.com/nknorg/nkn-sdk-go"

	"github.com/human-agent65535/modemdeck/internal/direct"
	"github.com/human-agent65535/modemdeck/internal/store"
)

type fakeDirect struct {
	settings direct.Settings
	peer     store.DirectPeer
	calls    []string
	err      error
	relayed  []string
}

func (*fakeDirect) SetRelay(direct.Relay) {}
func (f *fakeDirect) ReceiveRelay(address string, data []byte) bool {
	f.relayed = append(f.relayed, address+" "+string(data))
	return true
}
func (f *fakeDirect) Status(context.Context) (direct.Status, error) {
	return direct.Status{Settings: f.settings, Peers: []direct.PeerStatus{}}, nil
}
func (f *fakeDirect) Configure(_ context.Context, next direct.Settings) error {
	f.settings = next
	return f.err
}
func (f *fakeDirect) StartPairing(code string) error {
	f.calls = append(f.calls, "pair "+code)
	return f.err
}
func (f *fakeDirect) CancelPairing() { f.calls = append(f.calls, "cancel") }
func (f *fakeDirect) SavePeer(_ context.Context, peer store.DirectPeer) error {
	f.peer = peer
	return f.err
}
func (f *fakeDirect) RemovePeer(_ context.Context, id string) error {
	f.calls = append(f.calls, "remove "+id)
	return f.err
}
func (f *fakeDirect) Messages(context.Context, int) ([]store.DirectMessage, int, error) {
	return []store.DirectMessage{{PeerID: "p", MessageID: "m", PeerName: "Office", Body: "hi", OccurredAt: time.Unix(1, 0)}}, 1, f.err
}
func (f *fakeDirect) ReadMessages(context.Context) error {
	f.calls = append(f.calls, "read")
	return f.err
}
func (f *fakeDirect) DeleteMessages(_ context.Context, peer, id string) error {
	f.calls = append(f.calls, "delete "+peer+"/"+id)
	return f.err
}

func TestDirectConnectionSettings(t *testing.T) {
	t.Parallel()
	authenticator, session, csrf := newAPIAuthenticator(t)
	service := &fakeDirect{}
	api, err := New(&fakeRepository{}, Options{
		Authenticator: authenticator, Direct: service, disableLicenseEnforcement: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	const path = "/api/v1/settings/direct"
	call := func(method, path, body, csrf string) *httptest.ResponseRecorder {
		request := authorizedAPIRequest(method, path, bytes.NewReader([]byte(body)), session, csrf)
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		api.ServeHTTP(response, request)
		return response
	}
	expect := func(got *httptest.ResponseRecorder, status int, part string) {
		t.Helper()
		if got.Code != status || !strings.Contains(got.Body.String(), part) {
			t.Fatalf("status = %d %s, want %d %s", got.Code, got.Body, status, part)
		}
	}
	const settings = `{"enabled":true,"name":"Home","listen_port":47820,"relay":true}`
	assertAPIError(t, call(http.MethodPut, path, settings, ""), http.StatusForbidden, "csrf_failed")
	expect(call(http.MethodPut, path, settings, csrf), http.StatusOK, `"settings":`+settings)
	expect(call(http.MethodGet, path, "", ""), http.StatusOK, `"peers":[]`)
	expect(call(http.MethodPost, path+"/pairing", `{}`, csrf), http.StatusOK, "")
	expect(call(http.MethodPost, path+"/pairing", `{"code":"ABCD"}`, csrf), http.StatusOK, "")
	expect(call(http.MethodDelete, path+"/pairing", "", csrf), http.StatusOK, "")
	expect(call(http.MethodPut, path+"/peers", `{"id":"p","name":"Office","share_sms":true,"line_ids":["l"]}`, csrf), http.StatusOK, "")
	if service.peer.ID != "p" || !service.peer.ShareSMS || service.peer.ShareCalls || !slices.Equal(service.peer.LineIDs, []string{"l"}) {
		t.Fatalf("peer = %+v", service.peer)
	}
	expect(call(http.MethodDelete, path+"/peers?id=p", "", csrf), http.StatusOK, "")
	expect(call(http.MethodGet, path+"/messages", "", ""), http.StatusOK, `"unread":1`)
	expect(call(http.MethodPost, path+"/messages", "", csrf), http.StatusNoContent, "")
	expect(call(http.MethodDelete, path+"/messages?peer=p&id=m", "", csrf), http.StatusNoContent, "")
	// Half a name must not delete everything.
	assertAPIError(t, call(http.MethodDelete, path+"/messages?peer=p", "", csrf), http.StatusBadRequest, "invalid_argument")
	expect(call(http.MethodDelete, path+"/messages", "", csrf), http.StatusNoContent, "")
	want := []string{"pair ", "pair ABCD", "cancel", "remove p", "read", "delete p/m", "delete /"}
	if !slices.Equal(service.calls, want) {
		t.Fatalf("calls = %q", service.calls)
	}
	for _, test := range []struct {
		err    error
		status int
		code   string
	}{
		{direct.ErrInvalidCode, http.StatusUnprocessableEntity, "direct_code_invalid"},
		{direct.ErrDisabled, http.StatusConflict, "direct_disabled"},
		{direct.ErrTooManyPeers, http.StatusConflict, "direct_too_many_peers"},
		{store.ErrDirectPeerNotFound, http.StatusNotFound, "direct_peer_not_found"},
	} {
		service.err = test.err
		assertAPIError(t, call(http.MethodPost, path+"/pairing", `{}`, csrf), test.status, test.code)
	}
	for _, route := range []string{"", "/pairing", "/peers", "/messages"} {
		assertAPIError(t, call(http.MethodPatch, path+route, "", csrf), http.StatusMethodNotAllowed, "method_not_allowed")
	}

	if api.receiveDirect(&nkn.Message{Src: "x", Data: []byte("d")}) || len(service.relayed) != 0 {
		t.Fatal("an unencrypted NKN message was accepted")
	}
	if !api.receiveDirect(&nkn.Message{Src: "x", Data: []byte("d"), Encrypted: true}) || len(service.relayed) != 1 {
		t.Fatal("an encrypted NKN message was not passed on")
	}
	service.err = nil
	api.direct = nil
	assertAPIError(t, call(http.MethodGet, path, "", ""), http.StatusServiceUnavailable, "direct_unavailable")
}
