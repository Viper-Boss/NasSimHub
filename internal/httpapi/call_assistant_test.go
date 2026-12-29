// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/calllease"
	"github.com/human-agent65535/modemdeck/internal/store"
)

type callTestRepo struct {
	Repository
	aiStore
	account store.User
	prefs   store.AIRecord
}

func (r *callTestRepo) Users(context.Context) ([]store.User, error) {
	return []store.User{r.account}, nil
}
func (r *callTestRepo) AIRead(context.Context, string) (store.AIRecord, error) { return r.prefs, nil }
func (r *callTestRepo) CallLineID(context.Context, string) (string, error)     { return "line1", nil }

func assistantFixture(t *testing.T) (*API, *callTestRepo, auth.Principal) {
	t.Helper()
	api, _, _, p := scheduledSMSTestAPI(t)
	p.Role = auth.RoleAdmin
	prefs, err := api.aiSeal("settings/"+p.UserID, aiPreferences{Lines: []string{"line1"}})
	if err != nil {
		t.Fatal(err)
	}
	repo := &callTestRepo{Repository: api.repository, account: store.User{ID: p.UserID, Enabled: true, Role: p.Role, LineIDs: p.AllowedLineIDs}, prefs: store.AIRecord{Version: "v", Sealed: prefs}}
	api.repository = repo
	api.hub.dir, _ = api.homeSIMDataDirectory()
	api.hub.options = hubDefaults()
	api.hub.jobs = map[string]bool{}
	api.hub.options.approvedBy = p.UserID
	return api, repo, p
}

func TestAssistantLocalConsentAndSummary(t *testing.T) {
	api, repo, p := assistantFixture(t)
	t.Setenv("NASSIMHUB_AI_BASE_URL", "https://invalid.example")
	t.Setenv("NASSIMHUB_AI_KEY", "never-forward")
	t.Setenv("NASSIMHUB_LOCAL_TTS_URL", "")
	t.Setenv("NASSIMHUB_LOCAL_ASR_URL", "")
	if api.assistantReady() || assistantSpeechBase() != "" {
		t.Fatal("cloud bot enabled")
	}
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("unexpected key")
		}
		switch r.URL.Path {
		case "/audio/speech":
			body, _ := io.ReadAll(r.Body)
			if !bytes.Contains(body, []byte("自动语音助手")) || !bytes.Contains(body, []byte("录音")) {
				t.Error("disclosure missing")
			}
			w.Write(bytes.Repeat([]byte{1, 2}, 24000))
		case "/audio/transcriptions":
			io.WriteString(w, `{"text":"请回电"}`)
		default:
			t.Errorf("unexpected %v", r.URL.Path)
		}
	}))
	defer local.Close()
	t.Setenv("NASSIMHUB_LOCAL_TTS_URL", local.URL)
	t.Setenv("NASSIMHUB_LOCAL_ASR_URL", local.URL)
	if _, e := hubSpeech(t.Context(), "hello"); e != nil || !api.assistantReady() {
		t.Fatal(e)
	}
	save := func(actor auth.Principal, want int) {
		w := httptest.NewRecorder()
		r := newHomeSIMJSONRequest("PUT", "/api/v1/settings/hub/data?key=ops", strings.NewReader(`{"approvedBy":"spoof","revision":0,"value":{"assistant":true}}`))
		api.hubData(w, r.WithContext(auth.ContextWithPrincipal(t.Context(), actor)))
		if w.Code != want || strings.Contains(w.Body.String(), "approvedBy") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	save(auth.Principal{UserID: "member", Role: auth.RoleMember, AllowedLineIDs: p.AllowedLineIDs}, 403)
	save(p, 200)
	doc, err := api.hubRead("ops")
	if err != nil || doc.ApprovedBy != p.UserID || api.callAuthorized(t.Context(), p.UserID, "line2") {
		t.Fatal("bad approval")
	}
	wav := hubWave(8000, bytes.Repeat([]byte{1, 2}, 8000))
	api.storeVoicemail(t.Context(), "one", "line1", wav, api.hub.config())
	notes := api.hubInbox()
	if len(notes) != 1 || !notes[0].Local || notes[0].Summary != "请回电" || !strings.Contains(assistantNotice(notes[0]), "回电") {
		t.Fatal("local summary missing")
	}
	for _, secret := range []string{"验证码 123456", "one two three four", "一二三四五六", "0-1-2-3-4"} {
		if strings.Contains(assistantNotice(hubNote{Local: true, Transcript: secret, Summary: secret}), secret) {
			t.Fatal("notification included transcript")
		}
	}
	allowed := auth.ContextWithPrincipal(t.Context(), p)
	if len(api.visibleInbox(allowed)) != 1 || len(api.visibleInbox(t.Context())) != 0 {
		t.Fatal("assistant mailbox access")
	}
	if api.deleteVoiceNote(t.Context(), notes[0].VoiceID) == nil {
		t.Fatal("unscoped deletion")
	}
	if api.clearAssistantNotes(p.UserID, "unrelated") != nil || len(api.hubInbox()) != 1 {
		t.Fatal("unrelated line cleanup")
	}
	repo.prefs = store.AIRecord{}
	api.storeVoicemail(t.Context(), "two", "line1", wav, api.hub.config())
	if len(api.hubInbox()) != 1 || api.callAuthorized(t.Context(), p.UserID, "line1") {
		t.Fatal("revocation ignored")
	}
	if len(api.visibleInbox(allowed)) != 0 || api.clearAssistantNotes(p.UserID, "line1") != nil || len(api.hubInbox()) != 0 {
		t.Fatal("revoked note remained accessible")
	}
	if _, err := api.readVoice(notes[0].VoiceID); err == nil {
		t.Fatal("clip survived cleanup")
	}
}

type takeoverLease struct {
	CallLeaseService
	leaseMover
}
type takeoverMedia struct {
	CallMediaService
	mediaStager
}

func TestAssistantHandoffScopedAndCancellable(t *testing.T) {
	api, _, p := assistantFixture(t)
	api.hub.options.Assistant = true
	api.callLeases = takeoverLease{}
	api.callMedia = takeoverMedia{}
	transfer := &assistantTransfer{}
	closeOffer := api.offerAssistant(t.Context(), "call", "line1", calllease.Owner{HolderID: "pcm", SubjectID: "nas-assistant"}, transfer)
	defer closeOffer()
	create := func(actor auth.Principal, want int) deskReply {
		r := httptest.NewRequest("POST", "https://local/api/v1/calls/call/handoff", strings.NewReader(`{"action":"create"}`))
		r.Header.Set("Content-Type", "application/json")
		r = r.WithContext(contextWithCallLeaseSession(auth.ContextWithPrincipal(t.Context(), actor), auth.SessionToken("browser")))
		w := httptest.NewRecorder()
		api.callHandoff(w, r, "call")
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
		var reply deskReply
		if want == 200 && json.Unmarshal(w.Body.Bytes(), &reply) != nil {
			t.Fatal("invalid response")
		}
		return reply
	}
	create(auth.Principal{UserID: p.UserID, Role: auth.RoleMember, AllowedLineIDs: p.AllowedLineIDs}, 409)
	create(auth.Principal{UserID: p.UserID, Role: auth.RoleAdmin}, 404)
	reply := create(p, 200)
	if reply.State != "invited" || reply.Code != "" || reply.Ticket == "" || time.Until(reply.Expires) > 20*time.Second {
		t.Fatal("unexpected takeover authorization")
	}
	raw, _ := api.desks.tickets.Load(reply.Ticket)
	ticket := raw.(*deskTicket)
	closeOffer()
	if ticket.bridge.PhoneActive() || transfer.taken.Load() || api.deskFor("call") != nil {
		t.Fatal("stale offer")
	}
	create(p, 409)
}
