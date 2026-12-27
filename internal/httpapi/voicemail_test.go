// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"bytes"
	"encoding/json"
	"github.com/human-agent65535/modemdeck/internal/siphub"
	"github.com/human-agent65535/modemdeck/internal/store"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestVoiceMailboxWorksOfflineAndErasesClips(t *testing.T) {
	t.Setenv("NASSIMHUB_AI_BASE_URL", "")
	api, _, _, _ := scheduledSMSTestAPI(t)
	h := &api.hub
	h.dir, _ = api.homeSIMDataDirectory()
	h.options = hubDefaults()
	h.options.Mailbox = true
	h.ready = true
	h.jobs = map[string]bool{}
	wav := hubWave(16000, bytes.Repeat([]byte{12, 34}, 16000))
	for _, bad := range [][]byte{nil, wav[:43], wav[:48], hubWave(16000, make([]byte, 32000)), hubWave(11025, bytes.Repeat([]byte{12, 34}, 11025))} {
		if _, err := greetingPCM(bad); err == nil {
			t.Fatal("invalid format")
		}
	}
	post := func(req any, want int) []byte {
		data, _ := json.Marshal(req)
		w := httptest.NewRecorder()
		api.voicemailRequest(w, newHomeSIMJSONRequest("POST", "/api/v1/settings/hub/voicemail", bytes.NewReader(data)))
		if w.Code != want {
			t.Fatalf("status %d want %d", w.Code, want)
		}
		return w.Body.Bytes()
	}
	post(map[string]any{"action": "greeting", "wav": wav}, 400)
	post(map[string]any{"action": "greeting", "wav": wav, "notice": true}, 200)
	if len(h.customGreeting) != 48000 {
		t.Fatal("incorrect greeting PCM")
	}
	api.storeVoicemail(t.Context(), "call-id", wav, h.options)
	inbox := api.hubInbox()
	if len(inbox) != 1 || inbox[0].VoiceID == "" || inbox[0].Transcript != "" {
		t.Fatal("missing voice clip")
	}
	id := inbox[0].VoiceID
	b, e := os.ReadFile(api.voicePath(id))
	if e != nil || bytes.Contains(b, wav[100:200]) {
		t.Fatal("plaintext clip or missing")
	}
	if !bytes.Equal(wav, post(map[string]string{"action": "listen", "id": id}, 200)) {
		t.Fatal("audio mismatch")
	}
	post(map[string]string{"action": "listen", "id": "../config"}, 404)
	post(map[string]string{"action": "delete", "id": id}, 200)
	if _, e = os.Stat(api.voicePath(id)); !os.IsNotExist(e) || len(api.hubInbox()) != 0 || api.finishVoice(inbox[0]) == nil {
		t.Fatal("late ASR restored a deleted clip")
	}
}
func TestVoiceAnswerWaitsForPhones(t *testing.T) {
	opt := hubDefaults()
	opt.Mailbox = true
	c := store.Call{ID: "c", Phase: "ringing", Direction: "incoming"}
	p := siphub.IncomingPlan{Action: "mailbox", RingTime: 30 * time.Second}
	if homeAnswer(opt, c, 29*time.Second, true, p) != "" || homeAnswer(opt, c, 30*time.Second, true, p) != "answer" {
		t.Fatal("mailbox time")
	}
	p.Busy = true
	if homeAnswer(opt, c, time.Minute, true, p) != "" {
		t.Fatal("raced SIP")
	}
	p.Busy = false
	p.Action = "manual"
	if homeAnswer(opt, c, time.Minute, true, p) != "" {
		t.Fatal("manual line")
	}
	opt.Filter = true
	opt.Deny = []string{"123"}
	c.RemoteNumber = "123"
	if homeAnswer(opt, c, time.Second, false, p) != "reject" {
		t.Fatal("deny rule")
	}
}
func TestVoicePrivacyAndTimestamps(t *testing.T) {
	items := extractTodos("请回电。验证码 445566 请记录。请回电。记得带上钥匙！")
	if len(items) != 2 || strings.Contains(safeBrief("请回电 12345678"), "1234") {
		t.Fatal(items)
	}
	raw := []speechCue{{0, 1, "hello"}, {1, 3, "world"}}
	if len(verifiedCues(raw)) != 2 || localBrief("请回电。请带上钥匙。") == "" {
		t.Fatal("missing details")
	}
	raw[1].Start = 0.5
	if len(verifiedCues(raw)) > 0 {
		t.Fatal("overlap")
	}
}
