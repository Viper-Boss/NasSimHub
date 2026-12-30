package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/human-agent65535/modemdeck/internal/mobilepairing"
)

const mobileWebCookie = "__Host-nassimhub-mobile"

type mobileWebKey struct{}
type mobileWebTicket struct {
	key        [32]byte
	digest     mobilepairing.TokenDigest
	csrf, host string
	expires    time.Time
}
type mobileWebSessions struct {
	sync.Mutex
	tickets map[[32]byte]mobileWebTicket
}

func mobileWebFrom(r *http.Request) *mobileWebTicket {
	ticket, _ := r.Context().Value(mobileWebKey{}).(*mobileWebTicket)
	return ticket
}

// Open event streams perform periodic mobile credential rechecks. A replaced
// or expired ticket must stop authorizing the stream even if pairing is valid.
func (api *API) mobileWebCurrent(ctx context.Context) bool {
	ticket, _ := ctx.Value(mobileWebKey{}).(*mobileWebTicket)
	if ticket == nil {
		return true
	}
	api.mobileWeb.Lock()
	defer api.mobileWeb.Unlock()
	current, ok := api.mobileWeb.tickets[ticket.key]
	return ok && time.Now().Before(current.expires)
}

func (api *API) revokeMobileWeb(w http.ResponseWriter, r *http.Request, digest mobilepairing.TokenDigest) {
	api.mobileWeb.Lock()
	for id, ticket := range api.mobileWeb.tickets {
		if ticket.digest == digest {
			delete(api.mobileWeb.tickets, id)
		}
	}
	api.mobileWeb.Unlock()
	if mobileWebFrom(r) != nil {
		http.SetCookie(w, &http.Cookie{Name: mobileWebCookie, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
	}
}

// A WebView cannot attach a bearer to its media, WebSocket and SSE requests.
// Never give JavaScript the paired credential or persist it in the cookie jar.
func (api *API) createMobileWeb(w http.ResponseWriter, r *http.Request) bool {
	paired, ok := mobileAuthenticationFromContext(r.Context())
	if !ok || r.Header.Get("Authorization") == "" || r.Header.Get("Origin") != "" || r.Host == "" {
		writeError(w, 403, "mobile_required", "Use the native pairing client", "")
		return false
	}
	var buf [64]byte
	if _, err := rand.Read(buf[:]); err != nil {
		api.writeInternalError(w, r, "generate mobile web ticket", err)
		return false
	}
	id := base64.RawURLEncoding.EncodeToString(buf[:32])
	entry := mobileWebTicket{
		key: sha256.Sum256([]byte(id)), digest: paired.Digest,
		csrf: base64.RawURLEncoding.EncodeToString(buf[32:]), host: r.Host,
		expires: time.Now().Add(12 * time.Hour),
	}
	storage := &api.mobileWeb
	storage.Lock()
	defer storage.Unlock()
	if storage.tickets == nil {
		storage.tickets = make(map[[32]byte]mobileWebTicket)
	}
	for k, v := range storage.tickets {
		if v.digest == paired.Digest || !time.Now().Before(v.expires) {
			delete(storage.tickets, k)
		}
	}
	if len(storage.tickets) >= 256 {
		writeError(w, 429, "mobile_busy", "Try again later", "")
		return false
	}
	storage.tickets[entry.key] = entry
	w.Header().Set("Cache-Control", "no-store")
	http.SetCookie(w, &http.Cookie{Name: mobileWebCookie, Value: id, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	return true
}

// Only resolve the credential here. authorizeAPI applies the clone gate, reloads
// the principal, enforces the mobile allowlist and binds the correct call lease.
func (api *API) prepareMobileWeb(w http.ResponseWriter, r *http.Request) bool {
	cookie, err := r.Cookie(mobileWebCookie)
	if err != nil {
		return true
	}
	w.Header().Set("Cache-Control", "no-store")
	storage := &api.mobileWeb
	key := sha256.Sum256([]byte(cookie.Value))
	storage.Lock()
	entry, found := storage.tickets[key]
	storage.Unlock()
	if !found || !time.Now().Before(entry.expires) || !strings.EqualFold(entry.host, r.Host) {
		writeError(w, 401, "authentication_required", "Reconnect the mobile client", "")
		return false
	}
	origin := r.Header.Get("Origin")
	sameOrigin := strings.EqualFold(origin, "https://"+entry.host)
	unsafe := r.Method != "GET" && r.Method != "HEAD"
	fetch := r.Header.Get("Sec-Fetch-Site")
	_, browserErr := r.Cookie(sessionCookieName)
	if browserErr == nil || len(r.Header.Values("Authorization")) != 0 ||
		len(r.Header.Values("Origin")) > 1 || (origin != "" && !sameOrigin) ||
		(fetch != "same-origin" && !(fetch == "" && sameOrigin)) ||
		(unsafe && (!sameOrigin || subtle.ConstantTimeCompare([]byte(r.Header.Get(csrfHeaderName)), []byte(entry.csrf)) != 1)) {
		writeError(w, 403, "csrf_failed", "Same-origin mobile session required", "")
		return false
	}
	switch r.URL.Path {
	case "/api/v1/session":
		switch r.Method {
		case http.MethodGet:
			r.URL.Path = "/api/v1/mobile/session"
		case http.MethodDelete:
			r.URL.Path = "/api/v1/mobile/pairing"
		default:
			writeError(w, 403, "mobile_api_forbidden", "Disconnect before logging in", "")
			return false
		}
	case "/api/v1/setup", "/api/v1/provision", "/api/v1/provision/reset", "/api/v1/mobile/enrollment/exchange":
		writeError(w, 403, "mobile_api_forbidden", "Unavailable to paired clients", "")
		return false
	}
	*r = *r.WithContext(context.WithValue(r.Context(), mobileWebKey{}, &entry))
	return true
}
