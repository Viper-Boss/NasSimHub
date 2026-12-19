package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
)

type forwardFailure struct {
	reason string
	retry  bool
}

func (e *forwardFailure) Error() string { return e.reason }

func forwardTestError(err error) string {
	var failure *forwardFailure
	if errors.As(err, &failure) {
		switch failure.reason {
		case "credential":
			return "Credential is not set on the server or invalid"
		case "nkn_disabled":
			return "NKN 网络已关闭"
		default:
			return "Test rejected: " + failure.reason
		}
	}
	return "Test result unavailable"
}

// A 2xx from robot endpoints is not a delivery receipt. Never log the raw
// response or trust the provider's free-form message, which may include tokens.
func forwardBusinessResult(provider string, body io.Reader) error {
	if provider == "webhook" {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(body, 65537))
	if err != nil || len(data) > 65536 {
		return errors.New("unconfirmed provider result")
	}
	var result map[string]json.RawMessage
	if json.Unmarshal(data, &result) != nil {
		return errors.New("invalid provider result")
	}
	keys := []string{"code"}
	expected := "0"
	switch provider {
	case "dingtalk", "wecom":
		keys = []string{"errcode"}
	case "feishu":
		keys = []string{"code", "StatusCode"}
	case "pushplus":
		expected = "200"
	}
	confirmed := false
	for _, key := range keys {
		value, ok := result[key]
		if !ok {
			continue
		}
		code := string(bytes.TrimSpace(value))
		if len(code) >= 2 && code[0] == '"' && code[len(code)-1] == '"' {
			code = code[1 : len(code)-1]
		}
		if code == "" || strings.Trim(code, "-0123456789") != "" {
			return errors.New("invalid provider result")
		}
		if code != expected {
			return &forwardFailure{reason: "rejected", retry: code == "429"}
		}
		confirmed = true
	}
	if !confirmed {
		return errors.New("unconfirmed provider result")
	}
	return nil
}

type forwardDeliveryKey struct{}

func postForwarderJSON(ctx context.Context, transport http.RoundTripper, target string, provider string, payload map[string]any) error {
	endpoint, err := validateForwarderURL(target)
	if err != nil {
		return &forwardFailure{reason: "invalid"}
	}
	if transport == nil {
		return &forwardFailure{reason: "transport"}
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, forwarderRequestTimeout)
	defer cancel()
	// Keep the validated URL intact, including the provider's escaped path.
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "/", bytes.NewReader(encoded))
	if err != nil {
		return &forwardFailure{reason: "invalid"}
	}
	request.URL, request.Host = endpoint, endpoint.Host
	request.Header.Set("Content-Type", "application/json; charset=utf-8")
	if id, ok := ctx.Value(forwardDeliveryKey{}).(string); ok && provider == "webhook" {
		request.Header.Set("Idempotency-Key", id)
	}
	// Exactly one exchange. Never process Location headers for a message delivery.
	resp, err := transport.RoundTrip(request)
	if err != nil {
		var op *net.OpError
		var dns *net.DNSError
		if (errors.As(err, &op) && op.Op == "dial") || errors.As(err, &dns) {
			return &forwardFailure{reason: "offline", retry: true}
		}
		// A disconnect after writing bytes cannot distinguish success from failure.
		return errors.New("unconfirmed transport")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &forwardFailure{reason: "http", retry: resp.StatusCode == 429 || resp.StatusCode >= 500}
	}
	return forwardBusinessResult(provider, resp.Body)
}
