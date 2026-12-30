// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"github.com/human-agent65535/modemdeck/internal/calllease"
	"github.com/human-agent65535/modemdeck/internal/callmedia"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type qualityTestMedia struct {
	fakeCallMedia
	reads int
}

func (s *qualityTestMedia) PCMQuality(id string) (callmedia.PCMQuality, bool) {
	s.reads++
	return callmedia.PCMQuality{Dropped: 3}, id == "call-1"
}

func TestPCMQualityIsLeaseScoped(t *testing.T) {
	media := &qualityTestMedia{}
	leases := &fakeCallLeases{err: calllease.ErrNotOwner}
	api, err := New(&fakeRepository{}, Options{CallMedia: media, CallLeases: leases, disableAuthentication: true, disableLicenseEnforcement: true})
	if err != nil {
		t.Fatal(err)
	}
	query := func() *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		api.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/calls/call-1/media?quality=1", nil))
		return response
	}
	assertAPIError(t, query(), http.StatusConflict, "call_not_owned")
	if media.reads != 0 {
		t.Fatal("non-owner read metrics")
	}
	leases.err = nil
	got := query()
	if got.Code != 200 || got.Header().Get("Cache-Control") != "no-store" || !strings.Contains(got.Body.String(), `"dropped":3`) || strings.Contains(got.Body.String(), "call-1") {
		t.Fatalf("response %d %s", got.Code, got.Body)
	}
}
