package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/communication"
	"github.com/human-agent65535/modemdeck/internal/secretbox"
	"github.com/human-agent65535/modemdeck/internal/store"
)

type scheduledSMSTestSender struct {
	fakeCommunications
	attempts  int
	principal auth.Principal
}

func (sender *scheduledSMSTestSender) SendMessage(ctx context.Context, in communication.SendMessageInput) (store.Message, error) {
	sender.attempts++
	sender.principal, _ = auth.PrincipalFromContext(ctx)
	return sender.fakeCommunications.SendMessage(ctx, in)
}

func scheduledSMSTestAPI(t *testing.T) (*API, *scheduledSMSTestSender, *fakeUserRepository, auth.Principal) {
	t.Helper()
	box, err := secretbox.New(make([]byte, secretbox.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	actor := auth.Principal{UserID: "user1", Role: auth.RoleMember, AllowedLineIDs: []string{"line1"}}
	repo := &fakeUserRepository{
		fakeRepository: &fakeRepository{lines: []store.LineSummary{{ID: "line1", HomeCountryISO: "US"}}},
		users:          []store.User{{ID: actor.UserID, Role: actor.Role, Enabled: true, LineIDs: actor.AllowedLineIDs}},
	}
	sender := new(scheduledSMSTestSender)
	api := &API{repository: repo, communications: sender, settingsSecrets: box, logger: slog.New(slog.NewTextHandler(io.Discard, nil)), contactBackupDirectory: filepath.Join(t.TempDir(), "backups", "contacts")}
	return api, sender, repo, actor
}

func scheduledSMSRequest(t *testing.T, api *API, actor auth.Principal, method string, value any, status int) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(method, "/api/v1/messages/scheduled", bytes.NewReader(raw))
	r.Header.Set("Content-Type", "application/json")
	r = r.WithContext(auth.ContextWithPrincipal(t.Context(), actor))
	w := httptest.NewRecorder()
	api.scheduledSMS(w, r)
	if w.Code != status {
		t.Fatalf("%s: got %d want %d: %s", method, w.Code, status, w.Body)
	}
	return w.Body.Bytes()
}

func TestScheduledSMSDurableAuthorizedAndIdempotent(t *testing.T) {
	api, sender, _, actor := scheduledSMSTestAPI(t)
	due := time.Now().UTC().Add(time.Hour)
	input := scheduledSMSInput{RequestID: "example_123456", LineID: "line1", To: "+12025550123", Content: "private test text", SendAt: due}
	created := scheduledSMSRequest(t, api, actor, "POST", input, 201)
	if again := scheduledSMSRequest(t, api, actor, "POST", input, 201); !bytes.Equal(created, again) {
		t.Fatal("retry created a new task")
	}
	input.RequestID = "example_999999"
	if again := scheduledSMSRequest(t, api, actor, "POST", input, 201); !bytes.Equal(created, again) {
		t.Fatal("identical schedule created another task")
	}
	input.RequestID = "example_123456"
	input.Content = "edited"
	scheduledSMSRequest(t, api, actor, "POST", input, 409)
	input.LineID = "line2"
	scheduledSMSRequest(t, api, actor, "POST", input, 404)
	other := actor
	other.UserID = "other"
	if result := scheduledSMSRequest(t, api, other, "GET", nil, 200); !bytes.Contains(result, []byte(`"items":[]`)) {
		t.Fatal("leaked task to another owner")
	}
	var job scheduledSMSJob
	if err := json.Unmarshal(created, &job); err != nil {
		t.Fatal(err)
	}
	scheduledSMSRequest(t, api, other, "DELETE", map[string]string{"id": job.ID}, 404)
	db, err := api.openScheduledSMS(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var encrypted []byte
	if err = db.QueryRow("SELECT payload FROM jobs").Scan(&encrypted); err != nil || bytes.Contains(encrypted, []byte("private test text")) {
		t.Fatal("plaintext in queue", err)
	}
	if err = api.runScheduledSMS(t.Context(), db, due.Add(-time.Minute)); err != nil || sender.attempts != 0 {
		t.Fatal("ran too early", err)
	}
	for i := 0; i < 2; i++ {
		if err = api.runScheduledSMS(t.Context(), db, due); err != nil {
			t.Fatal(err)
		}
	}
	if sender.attempts != 1 || sender.principal.UserID != actor.UserID || sender.messageInput.Text != "private test text" || !strings.HasPrefix(sender.messageInput.RequestID, reservedInternalRequestIDPrefix) {
		t.Fatalf("unexpected dispatch %+v", sender.messageInput)
	}
	scheduledSMSRequest(t, api, actor, "DELETE", map[string]string{"id": job.ID}, 409)
	if result := scheduledSMSRequest(t, api, actor, "GET", nil, 200); !bytes.Contains(result, []byte(`"state":"submitted"`)) {
		t.Fatalf("unexpected state %s", result)
	}
}

func TestScheduledSMSSuppressesUnsafeDispatch(t *testing.T) {
	for _, mode := range []string{"canceled", "revoked", "expired", "interrupted", "uncertain", "guard"} {
		t.Run(mode, func(t *testing.T) {
			api, sender, repo, actor := scheduledSMSTestAPI(t)
			due := time.Now().UTC().Add(time.Hour)
			input := scheduledSMSInput{RequestID: "example_123456", LineID: "line1", To: "+12025550123", Content: "test", SendAt: due}
			raw := scheduledSMSRequest(t, api, actor, "POST", input, 201)
			var job scheduledSMSJob
			if err := json.Unmarshal(raw, &job); err != nil {
				t.Fatal(err)
			}
			db, err := api.openScheduledSMS(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			want, attempts := "failed", 0
			switch mode {
			case "canceled":
				scheduledSMSRequest(t, api, actor, "DELETE", map[string]string{"id": job.ID}, 204)
				want = "canceled"
			case "revoked":
				repo.users[0].LineIDs = nil
			case "expired":
				due = due.Add(time.Hour)
			case "interrupted":
				if _, err = db.Exec("UPDATE jobs SET state='sending',claimed=0"); err != nil {
					t.Fatal(err)
				}
				want = "uncertain"
			case "uncertain":
				sender.messageError = communication.ErrUnavailable
				want, attempts = "uncertain", 1
			case "guard":
				api.licenseEnforced = true
				guard, _ := api.messageGuardStore()
				for _, number := range []string{"101", "102", "103"} {
					guard.Attempt(number)
				}
			}
			for i := 0; i < 2; i++ {
				if err = api.runScheduledSMS(t.Context(), db, due); err != nil {
					t.Fatal(err)
				}
			}
			var state string
			if err = db.QueryRow("SELECT state FROM jobs").Scan(&state); err != nil || state != want || sender.attempts != attempts {
				t.Fatalf("state=%s attempts=%d err=%v", state, sender.attempts, err)
			}
		})
	}
}

func TestScheduledSMSConcurrentWorkersClaimOnce(t *testing.T) {
	api, sender, _, actor := scheduledSMSTestAPI(t)
	due := time.Now().UTC().Add(time.Hour)
	input := scheduledSMSInput{RequestID: "example_123456", LineID: "line1", To: "+12025550123", Content: "test", SendAt: due}
	scheduledSMSRequest(t, api, actor, "POST", input, 201)
	start := make(chan struct{})
	result := make(chan error, 2)
	for i := 0; i < 2; i++ {
		db, err := api.openScheduledSMS(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		go func() {
			<-start
			result <- api.runScheduledSMS(t.Context(), db, due)
		}()
	}
	close(start)
	for i := 0; i < 2; i++ {
		if err := <-result; err != nil {
			t.Error(err)
		}
	}
	if sender.attempts != 1 {
		t.Fatalf("dispatch attempts=%d", sender.attempts)
	}
}
