package webpush

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maximumEndpointLength = 2048
	tokenLifetime         = 12 * time.Hour
	// Push services require a way to reach the operator of the sending
	// software. This names the project and nothing about the installation.
	contact = "https://github.com/Viper-Boss/NasSimHub"
)

var ErrInvalidSubscription = errors.New("the browser's push subscription is not usable")

// The endpoint comes from a signed-in browser, and this gateway sits inside a
// home network. Only the push services that browsers really use are contacted,
// so a subscription can never turn into a request to a router or a NAS.
var (
	pushHosts = map[string]bool{
		"fcm.googleapis.com": true, // Chrome, Samsung Internet, Opera, Brave
		"jmt17.google.com":   true, // Chrome, alternative FCM front end
		"web.push.apple.com": true, // Safari and Home Screen web apps
	}
	pushSuffixes = []string{
		".push.services.mozilla.com", // Firefox
		".notify.windows.com",        // Edge on Windows
		".push.apple.com",
	}
)

func validateEndpoint(value string) (*url.URL, error) {
	if len(value) > maximumEndpointLength {
		return nil, ErrInvalidSubscription
	}
	endpoint, err := url.Parse(value)
	if err != nil || endpoint.Scheme != "https" || endpoint.User != nil ||
		endpoint.Fragment != "" || endpoint.Opaque != "" || endpoint.Port() != "" ||
		endpoint.Host != strings.ToLower(endpoint.Host) {
		return nil, ErrInvalidSubscription
	}
	if pushHosts[endpoint.Host] {
		return endpoint, nil
	}
	for _, suffix := range pushSuffixes {
		if strings.HasSuffix(endpoint.Host, suffix) {
			return endpoint, nil
		}
	}
	return nil, ErrInvalidSubscription
}

// ParseProxy reads the optional proxy for requests to push services.
func ParseProxy(value string) (*url.URL, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	proxy, err := url.Parse(value)
	if err != nil || proxy.Host == "" {
		// The value can hold a password, so it is not repeated here.
		return nil, errors.New("Web Push proxy must be a URL such as socks5h://192.0.2.10:1080")
	}
	switch proxy.Scheme {
	case "http", "https", "socks5", "socks5h":
		return proxy, nil
	}
	return nil, errors.New("Web Push proxy must use http, https, socks5 or socks5h")
}

// responseError is a push service's refusal. It never carries the endpoint:
// that address is all anyone needs to recognise the browser.
type responseError struct {
	status     int
	retryAfter time.Duration
}

func (err *responseError) Error() string {
	return "push service answered HTTP " + strconv.Itoa(err.status)
}

func (err *responseError) gone() bool {
	return err.status == http.StatusNotFound || err.status == http.StatusGone
}

func (err *responseError) temporary() bool {
	return err.status == http.StatusRequestTimeout ||
		err.status == http.StatusTooManyRequests || err.status >= 500
}

// errUnreachable replaces transport errors, whose text would repeat the
// endpoint in the log.
var errUnreachable = errors.New("push service could not be reached")

type client struct {
	http     *http.Client
	now      func() time.Time
	validate func(string) (*url.URL, error)

	mu     sync.Mutex
	key    identity
	tokens map[string]signedToken
}

type signedToken struct {
	header  string
	expires time.Time
}

func newClient(transport http.RoundTripper, proxy *url.URL, now func() time.Time) *client {
	if transport == nil {
		// http.ProxyURL(nil) is a direct connection.
		transport = &http.Transport{
			Proxy:                 http.ProxyURL(proxy),
			ForceAttemptHTTP2:     true,
			TLSHandshakeTimeout:   8 * time.Second,
			ResponseHeaderTimeout: 8 * time.Second,
			IdleConnTimeout:       90 * time.Second,
			MaxIdleConnsPerHost:   2,
		}
	}
	return &client{
		http: &http.Client{
			Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		now:      now,
		validate: validateEndpoint,
		tokens:   make(map[string]signedToken),
	}
}

func (client *client) setIdentity(key identity) {
	client.mu.Lock()
	defer client.mu.Unlock()
	client.key = key
	client.tokens = make(map[string]signedToken)
}

func (client *client) publicKey() string {
	client.mu.Lock()
	defer client.mu.Unlock()
	return client.key.public
}

func (client *client) authorization(audience string) (string, error) {
	client.mu.Lock()
	defer client.mu.Unlock()
	now := client.now()
	if token, ok := client.tokens[audience]; ok && token.expires.Sub(now) > tokenLifetime/2 &&
		!token.expires.After(now.Add(tokenLifetime)) {
		return token.header, nil
	}
	if client.key.private == nil {
		return "", errors.New("Web Push identity is not loaded")
	}
	expires := now.Add(tokenLifetime)
	header, err := client.key.authorization(audience, contact, expires)
	if err != nil {
		return "", err
	}
	client.tokens[audience] = signedToken{header: header, expires: expires}
	return header, nil
}

func (client *client) send(
	ctx context.Context,
	endpoint, p256dh, authSecret string,
	payload []byte,
	lifetime time.Duration,
) error {
	target, err := client.validate(endpoint)
	if err != nil {
		return err
	}
	body, err := encrypt(payload, p256dh, authSecret)
	if err != nil {
		return err
	}
	authorization, err := client.authorization(target.Scheme + "://" + target.Host)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), strings.NewReader(string(body)))
	if err != nil {
		return ErrInvalidSubscription
	}
	request.Header.Set("Authorization", authorization)
	request.Header.Set("Content-Encoding", "aes128gcm")
	request.Header.Set("Content-Type", "application/octet-stream")
	request.Header.Set("TTL", strconv.FormatInt(max(0, int64(lifetime/time.Second)), 10))
	request.Header.Set("Urgency", "high")
	request.Header.Set("User-Agent", "NasSimHub")
	response, err := client.http.Do(request)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return fmt.Errorf("%w: %w", errUnreachable, context.Canceled)
		}
		return errUnreachable
	}
	defer response.Body.Close()
	_, _ = io.CopyN(io.Discard, response.Body, 4096)
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		return nil
	}
	seconds, _ := strconv.Atoi(response.Header.Get("Retry-After"))
	return &responseError{
		status:     response.StatusCode,
		retryAfter: time.Duration(max(0, min(seconds, 3600))) * time.Second,
	}
}
