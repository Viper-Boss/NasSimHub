package httpapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/agent/internal/datagram"
)

func TestOneDatagramPortAtATime(t *testing.T) {
	t.Parallel()
	server := httptest.NewUnstartedServer(NewWithOptions(nil, "test", Options{}))
	server.Config.ReadTimeout = 200 * time.Millisecond
	server.Start()
	defer server.Close()
	open := func(query, protocol string) *http.Response {
		request, err := http.NewRequest(http.MethodGet, server.URL+"/v1/datagram?"+query, nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Connection", "Upgrade")
		request.Header.Set("Upgrade", protocol)
		response, err := server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		return response
	}
	for query, want := range map[string]int{"port=53": http.StatusBadRequest, "port=x": http.StatusBadRequest} {
		response := open(query, datagram.Protocol)
		_ = response.Body.Close()
		if response.StatusCode != want {
			t.Fatalf("%s: status %d", query, response.StatusCode)
		}
	}
	response := open("port=0", "websocket")
	_ = response.Body.Close()
	if response.StatusCode != http.StatusUpgradeRequired {
		t.Fatalf("other protocol: status %d", response.StatusCode)
	}

	first := open("port=0", datagram.Protocol)
	if first.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("status %d", first.StatusCode)
	}
	second := open("port=0", datagram.Protocol)
	_ = second.Body.Close()
	if second.StatusCode != http.StatusConflict {
		t.Fatalf("second port: status %d", second.StatusCode)
	}
	header := make([]byte, 21)
	if _, err := io.ReadFull(first.Body, header); err != nil {
		t.Fatalf("no address report: %v", err)
	}
	// The server's request timeout must not end the port.
	ended := make(chan struct{})
	go func() { _, _ = io.Copy(io.Discard, first.Body); close(ended) }()
	select {
	case <-ended:
		t.Fatal("closed by the request timeout")
	case <-time.After(500 * time.Millisecond):
	}
	_ = first.Body.Close()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		again := open("port=0", datagram.Protocol)
		_ = again.Body.Close()
		if again.StatusCode == http.StatusSwitchingProtocols {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the port was never released: %d", again.StatusCode)
		}
	}
}
