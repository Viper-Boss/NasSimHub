package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/mobilepairing"
)

func TestMobileWebSession(t *testing.T) {
	token, digest, err := mobilepairing.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	repo := &fakeMobilePairingRepository{fakeRepository: &fakeRepository{mobileFound: true, mobilePrincipal: auth.Principal{UserID: "paired", Username: "phone", Role: auth.RoleMember, IOSPairingEnabled: true, AllowedLineIDs: []string{"line-1"}}}}
	api, err := New(repo, Options{disableAuthentication: true})
	if err != nil {
		t.Fatal(err)
	}
	run := func(r *http.Request, want int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("expected %d, got %d for %s %s: %s", want, w.Code, r.Method, r.URL.Path, w.Body.String())
		}
		return w
	}
	issue := func() *http.Cookie {
		r := httptest.NewRequest("GET", "https://hub.test/api/v1/mobile/session", nil)
		r.Header.Set("Authorization", "Bearer "+string(token))
		r.Header.Set("X-NasSimHub-Web-Session", "1")
		w := run(r, 200)
		c := w.Result().Cookies()[0]
		if !c.Secure || !c.HttpOnly || c.Domain != "" || c.Path != "/" || c.SameSite != http.SameSiteStrictMode || c.Name != mobileWebCookie || strings.Contains(w.Header().Get("Set-Cookie"), string(token)) {
			t.Fatal("unsafe mobile cookie")
		}
		return c
	}
	c := issue()
	web := func(method, path string) *http.Request {
		r := httptest.NewRequest(method, "https://hub.test/api/v1/"+path, nil)
		r.AddCookie(c)
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		return r
	}
	var session sessionResponse
	w := run(web("GET", "session"), 200)
	if json.Unmarshal(w.Body.Bytes(), &session) != nil || !session.Authenticated || session.CSRFToken == "" || session.Username != "phone" || len(session.AllowedLineIDs) != 1 || session.AllowedLineIDs[0] != "line-1" {
		t.Fatal("incorrect principal or csrf")
	}
	run(web("GET", "users"), 403)
	run(web("POST", "session"), 403)
	run(web("DELETE", "session"), 403)
	for _, origin := range []string{"", "https://other.test", "https://hub.test:444", "http://hub.test"} {
		r := web("DELETE", "session")
		r.Header.Set("Origin", origin)
		r.Header.Set(csrfHeaderName, session.CSRFToken)
		run(r, 403)
	}
	r := web("DELETE", "session")
	r.Header.Set("Origin", "https://hub.test")
	run(r, 403)
	if repo.revokedTokenDigest == digest {
		t.Fatal("revocation ran without CSRF")
	}
	r = web("GET", "session")
	r.Header.Set("Sec-Fetch-Site", "same-site")
	run(r, 403)
	r = web("GET", "session")
	r.Header.Set("Authorization", "Bearer "+string(token))
	run(r, 403)
	r = web("GET", "session")
	r.Host = "other.test"
	run(r, 401)
	repo.mobilePrincipal.IOSPairingEnabled = false
	run(web("GET", "session"), 401)
	repo.mobilePrincipal.IOSPairingEnabled = true
	repo.mobileFound = false
	run(web("GET", "session"), 401)
	repo.mobileFound = true
	r = web("DELETE", "session")
	r.Header.Set("Origin", "https://hub.test")
	r.Header.Set(csrfHeaderName, session.CSRFToken)
	run(r, 204)
	if repo.revokedTokenDigest != digest {
		t.Fatal("wrong credential revoked")
	}
	run(web("GET", "session"), 401)
	c = issue()
	stream := web("GET", "session")
	run(stream, 200)
	if _, scoped, err := api.currentStreamPrincipal(stream); !scoped || err != nil {
		t.Fatal("mobile stream cannot reauthorize")
	}
	next := issue()
	if _, _, err := api.currentStreamPrincipal(stream); err == nil {
		t.Fatal("old stream survived ticket rotation")
	}
	run(web("GET", "session"), 401)
	c = next
	for k, v := range api.mobileWeb.tickets {
		v.expires = time.Now().Add(-time.Minute)
		api.mobileWeb.tickets[k] = v
	}
	run(web("GET", "session"), 401)
}
