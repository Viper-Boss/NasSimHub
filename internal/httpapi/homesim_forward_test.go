package httpapi

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func TestValidateForwarderURLBlocksSSRFTargets(t *testing.T) {
	t.Parallel()

	blocked := []string{
		"http://example.com/webhook",
		"file:///etc/passwd",
		"https://127.0.0.1/hook",
		"https://127.0.0.1:8443/hook",
		"https://169.254.169.254/latest/meta-data",
		"https://10.0.0.1/hook",
		"https://172.16.0.1/hook",
		"https://192.168.1.1/hook",
		"https://100.64.0.1/hook",
		"https://[::1]/hook",
		"https://[fe80::1]/hook",
		"https://localhost/hook",
		"https://[fe80::1%25eth0]/hook",
		"https://example.com:65536/hook",
		"https://example.com:0/hook",
		"https://bad..example.com/hook",
		"https://api.localhost/hook",
		"https://nas.local/hook",
		"https://metadata.internal/hook",
		"https://user:pass@example.com/hook",
		"https://example.com/hook#frag",
		"",
	}
	for _, target := range blocked {
		if _, err := validateForwarderURL(target); err == nil {
			t.Errorf("validateForwarderURL(%q) unexpectedly succeeded", target)
		}
		if err := postForwarderJSON(context.Background(), nil, target, "", map[string]any{"ok": true}); err == nil {
			t.Errorf("postForwarderJSON(%q) unexpectedly succeeded", target)
		}
	}

	allowed := []string{
		"https://hooks.example.com/services/abc",
		"https://oapi.dingtalk.com/robot/send?access_token=abc",
		"https://open.feishu.cn/open-apis/bot/v2/hook/abc",
	}
	for _, target := range allowed {
		if _, err := validateForwarderURL(target); err != nil {
			t.Errorf("validateForwarderURL(%q) failed: %v", target, err)
		}
	}
}

type forwarderTestDial func(context.Context, string, string) (net.Conn, error)

func (f forwarderTestDial) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return f(ctx, network, address)
}

func TestDialForwarderRejectsNonPublicDestinationBeforeCallingTransport(t *testing.T) {
	t.Parallel()
	dial := forwarderTestDial(func(context.Context, string, string) (net.Conn, error) {
		t.Error("transport received an internal destination")
		return nil, nil
	})
	for _, address := range []string{"127.0.0.1:443", "100.64.0.1:443", "[fc00::1]:443"} {
		if _, err := dialForwarderDestination(t.Context(), dial, "tcp", address); err == nil {
			t.Errorf("expected destination to be rejected: %s", address)
		}
	}
}

func TestPostForwarderJSONRejectsRedirectsAndUsesValidatedURL(t *testing.T) {
	t.Parallel()

	calls := 0
	redirectTransport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if _, ok := req.Context().Deadline(); !ok || req.Host != "hooks.example.com" {
			t.Fatal("missing delivery deadline or invalid destination")
		}
		return &http.Response{
			StatusCode: http.StatusFound,
			Header:     http.Header{"Location": {"https://127.0.0.1/secret"}},
			Body:       io.NopCloser(strings.NewReader("")),
		}, nil
	})
	if err := postForwarderJSON(context.Background(), redirectTransport, "https://hooks.example.com/test", "webhook", map[string]any{"k": "v"}); err == nil {
		t.Fatal("expected redirect to be rejected")
	}
	if calls != 1 {
		t.Fatal("unexpected redirect request")
	}

	okTransport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != "https://hooks.example.com/test%2Fpath?q=%2F" {
			t.Errorf("unexpected URL: %s", req.URL.String())
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("{}")),
		}, nil
	})
	if err := postForwarderJSON(context.Background(), okTransport, "https://HOOKS.example.com/test%2Fpath?q=%2F", "webhook", map[string]any{"k": "v"}); err != nil {
		t.Fatalf("unexpected error for valid URL: %v", err)
	}
}
