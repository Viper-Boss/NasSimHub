package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLocalRecordingDoesNotUseCloudOrFollowRedirects(t *testing.T) {
	t.Setenv("NASSIMHUB_AI_KEY", "private")
	t.Setenv("NASSIMHUB_AI_BASE_URL", "https://example.invalid/v1")
	for _, url := range []string{"", "http://localhost:9000", "http://127.0.0.1@example.org", "https://127.0.0.2.example.org/v1", "https://example.org/v1"} {
		t.Setenv("NASSIMHUB_LOCAL_ASR_URL", url)
		if localRecordingBase() != "" {
			t.Fatal("accepted non-loopback origin")
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect/audio/transcriptions" {
			http.Redirect(w, r, "/unexpected", http.StatusTemporaryRedirect)
			return
		}
		if r.URL.Path != "/v1/audio/transcriptions" || r.Header.Get("Authorization") != "" || !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
			t.Error("unexpected outbound request")
			return
		}
		_, _ = w.Write([]byte(`{"text":" transcript "}`))
	}))
	defer srv.Close()
	t.Setenv("NASSIMHUB_LOCAL_ASR_URL", srv.URL+"/v1")
	n, err := analyzeRecording(context.Background(), "a", "recording", "recording.ogg", make([]byte, 70), true)
	if err != nil || n.Transcript != "transcript" || n.Summary != "" {
		t.Fatal("local transcription failed", err)
	}
	t.Setenv("NASSIMHUB_LOCAL_ASR_URL", srv.URL+"/redirect")
	if _, err := analyzeRecording(context.Background(), "a", "recording", "recording.ogg", make([]byte, 70), true); err == nil {
		t.Fatal("followed redirect")
	}
}
