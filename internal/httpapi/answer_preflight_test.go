// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/human-agent65535/modemdeck/internal/calllease"
	"github.com/human-agent65535/modemdeck/internal/store"
)

type answerRecordingProbe struct {
	*fakeRecordingService
	leases      *fakeCallLeases
	settingsErr error
	reads       int
	earlyWrite  bool
	lateRead    bool
}

func (p *answerRecordingProbe) Settings(context.Context) (store.RecordingSettings, error) {
	p.reads++
	p.lateRead = p.leases.claims != 0
	return store.RecordingSettings{DefaultEnabled: true}, p.settingsErr
}

func (p *answerRecordingProbe) SetEnabled(ctx context.Context, id string, enabled bool) (store.CallRecordingState, error) {
	p.earlyWrite = p.leases.claims != 1 || p.leases.err != nil
	return p.fakeRecordingService.SetEnabled(ctx, id, enabled)
}

func TestAnswerRecordingPreflight(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		override    bool
		unavailable bool
		replay      bool
		readErr     error
		claimErr    error
		writeErr    error
		status      int
		wantReads   int
		wantClaims  int
		wantWrite   bool
		wantAnswer  int
	}{
		{name: "explicit choice without recorder", override: true, unavailable: true, status: http.StatusServiceUnavailable},
		{name: "default lookup failed", readErr: errors.New("default unavailable"), status: http.StatusInternalServerError, wantReads: 1},
		{name: "answer replay skips lookup", replay: true, readErr: errors.New("unexpected lookup"), status: http.StatusAccepted},
		{name: "another owner", claimErr: calllease.ErrCallOwned, status: http.StatusConflict, wantReads: 1, wantClaims: 1},
		{name: "write outcome uncertain", writeErr: errors.New("unknown"), status: http.StatusInternalServerError, wantReads: 1, wantClaims: 1, wantWrite: true},
		{name: "use default", status: http.StatusAccepted, wantReads: 1, wantClaims: 1, wantWrite: true, wantAnswer: 1},
		{name: "override skips default", override: true, readErr: errors.New("unexpected lookup"), status: http.StatusAccepted, wantClaims: 1, wantWrite: true, wantAnswer: 1},
		{name: "no recording requested or installed", unavailable: true, status: http.StatusAccepted, wantClaims: 1, wantAnswer: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			leases := &fakeCallLeases{err: tc.claimErr}
			probe := &answerRecordingProbe{
				fakeRecordingService: &fakeRecordingService{toggleError: tc.writeErr},
				leases:               leases,
				settingsErr:          tc.readErr,
			}
			comms := &fakeCommunications{actionReplay: tc.replay}
			options := Options{
				Communications:            comms,
				CallLeases:                leases,
				disableAuthentication:     true,
				disableLicenseEnforcement: true,
			}
			if !tc.unavailable {
				options.Recording = probe
			}
			api, err := New(&fakeRepository{}, options)
			if err != nil {
				t.Fatal(err)
			}
			body := `{"request_id":"answer-1"}`
			if tc.override {
				body = `{"request_id":"answer-1","recording_enabled":false}`
			}
			request := httptest.NewRequest(http.MethodPost, "/api/v1/calls/call-1/answer", strings.NewReader(body))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			api.ServeHTTP(response, request)
			if response.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", response.Code, tc.status, response.Body.String())
			}
			if probe.reads != tc.wantReads || probe.lateRead || probe.earlyWrite || (probe.toggleCallID != "") != tc.wantWrite {
				t.Fatalf("recording order: reads=%d late=%v early=%v write=%q", probe.reads, probe.lateRead, probe.earlyWrite, probe.toggleCallID)
			}
			if tc.wantWrite && (probe.toggleCallID != "call-1" || probe.toggleEnabled == tc.override) {
				t.Fatal("wrong call or recording choice")
			}
			if leases.claims != tc.wantClaims || leases.releases != 0 || leases.revokedHolderID != "" || leases.revokedSubjectID != "" || comms.actionCalls != tc.wantAnswer {
				t.Fatalf("lease or action mismatch: claims=%d releases=%d answers=%d", leases.claims, leases.releases, comms.actionCalls)
			}
		})
	}
}
