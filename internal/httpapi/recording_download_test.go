// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/recording"
	"github.com/human-agent65535/modemdeck/internal/store"
)

func TestRecordingPlaybackAndResume(t *testing.T) {
	const url = "/api/v1/calls/call-one/recordings/segment-one/download"
	const audio = "OggSdata"
	for _, tc := range []struct {
		name, method, line, requested string
		status                        int
		content, length, contentRange string
	}{
		{"probe", "HEAD", "allowed", "", 200, "", "8", ""},
		{"probe ignores range", "HEAD", "allowed", "bytes=2-4", 200, "", "8", ""},
		{"seek", "GET", "allowed", "bytes=2-4", 206, "gSd", "3", "bytes 2-4/8"},
		{"resume", "GET", "allowed", "bytes=4-", 206, "data", "4", "bytes 4-7/8"},
		{"suffix", "GET", "allowed", "bytes=-2", 206, "ta", "2", "bytes 6-7/8"},
		{"unsatisfiable", "GET", "allowed", "bytes=10-", 416, "", "", "bytes */8"},
		{"hidden probe", "HEAD", "hidden", "", 404, "", "", ""},
		{"hidden seek", "GET", "hidden", "bytes=2-4", 404, "", "", ""},
		{"post", "POST", "allowed", "", 405, "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			segment := store.RecordingSegment{ID: "segment-one", CallID: "call-one", RelativePath: "call-one/segment-one.ogg", SizeBytes: int64(len(audio)), Status: store.RecordingSegmentReady}
			service := &fakeRecordingService{download: recording.Download{Segment: segment, File: &recordingReadSeekCloser{Reader: bytes.NewReader([]byte(audio))}}}
			api, err := New(&fakeRepository{callLineID: tc.line}, Options{Recording: service, disableAuthentication: true, disableLicenseEnforcement: true})
			if err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest(tc.method, url, nil)
			r = r.WithContext(auth.ContextWithPrincipal(r.Context(), auth.Principal{UserID: "member", Role: auth.RoleMember, AllowedLineIDs: []string{"allowed"}}))
			if tc.requested != "" {
				r.Header.Set("Range", tc.requested)
			}
			w := httptest.NewRecorder()
			api.ServeHTTP(w, r)
			if w.Code != tc.status {
				t.Fatalf("status=%d want %d", w.Code, tc.status)
			}
			h := w.Result().Header
			if h.Get("Content-Range") != tc.contentRange {
				t.Errorf("content-range=%q", h.Get("Content-Range"))
			}
			if tc.status == 404 || tc.status == 405 {
				if service.downloadCallID != "" {
					t.Fatal("download opened without authorization or valid method")
				}
				if tc.status == 405 && h.Get("Allow") != "GET, HEAD" {
					t.Fatal("missing allowed methods")
				}
				return
			}
			if h.Get("Cache-Control") != "private, no-store" {
				t.Errorf("cache-control=%q", h.Get("Cache-Control"))
			}
			if tc.status == 416 {
				if h.Get("Content-Disposition") != "" || strings.Contains(w.Body.String(), audio) {
					t.Fatal("invalid range returned as recording")
				}
				return
			}
			if h.Get("Content-Type") != "audio/ogg" || h.Get("Accept-Ranges") != "bytes" || h.Get("Content-Length") != tc.length || w.Body.String() != tc.content {
				t.Errorf("unexpected audio response: %v body=%q", h, w.Body.String())
			}
			if h.Get("Content-Disposition") != "attachment; filename=\"segment-one.ogg\"" {
				t.Fatal("unexpected download name")
			}
		})
	}
}
