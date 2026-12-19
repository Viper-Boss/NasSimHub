package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSummarySharesParallelNKNQueries(t *testing.T) {
	var requests atomic.Int32
	ready := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Method string
			Params struct{ Topic string }
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.Method != "getsubscriberscount" {
			t.Error("expected only counts")
			w.WriteHeader(400)
			return
		}
		if requests.Add(1) == 3 {
			close(ready)
		}
		select {
		case <-ready:
		case <-time.After(time.Second):
			t.Error("serial requests")
			return
		}
		switch body.Params.Topic {
		case nknNetworkTopic:
			fmt.Fprint(w, `{"result":0}`)
		case "modemdecknet-30d":
			fmt.Fprint(w, `{"result":-1}`)
		case "modemdecknet-90d":
			fmt.Fprint(w, `{"result":42}`)
		default:
			t.Error("unexpected topic")
		}
	}))
	defer server.Close()
	var cache nknCountCache
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			var result nknNetworkPeersResponse
			cache.fill(&result, []string{server.URL})
			if result.Active24h == nil || *result.Active24h != 0 || result.ActiveMonth != nil || result.Active90d == nil || *result.Active90d != 42 || result.FetchedAt.IsZero() {
				t.Errorf("bad summary: %+v", result)
			}
		})
	}
	wg.Wait()
	if requests.Load() != 3 {
		t.Errorf("got %d queries", requests.Load())
	}
}

func TestNKNCountFailover(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503); fmt.Fprint(w, `{"result":500}`) }))
	defer bad.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"result":3}`) }))
	defer good.Close()
	result := nknWindowCountsFrom([]string{bad.URL, good.URL})
	for _, window := range nknNetworkWindows {
		if result[window.Key] != 3 {
			t.Errorf("bad count for %s", window.Key)
		}
	}
}
