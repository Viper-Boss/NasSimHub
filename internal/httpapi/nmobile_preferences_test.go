package httpapi

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/auth"
	nkn "github.com/nknorg/nkn-sdk-go"
)

func TestChatPrivatePreferences(t *testing.T) {
	api, _, _, p := scheduledSMSTestAPI(t)
	call := func(body string, status int) chatPreferences {
		r := httptest.NewRequest("POST", "https://example.invalid/api/v1/nkn/chat/preferences", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		api.chatPreferences(w, r.WithContext(auth.ContextWithPrincipal(t.Context(), p)))
		if w.Code != status {
			t.Fatalf("%d: %s", w.Code, w.Body)
		}
		var out chatPreferences
		if status == 200 && json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal("bad result")
		}
		return out
	}
	read := `{"action":"read"}`
	call(read, 403)
	p.Role = auth.RoleAdmin
	save := `{"action":"save","threads":[{"peer":"test.` + strings.Repeat("a", 64) + `","draft":"not public","pinned":true}]}`
	call(strings.Replace(save, "not public", strings.Repeat("x", 2001), 1), 400)
	result := call(save, 200)
	if result.Revision == "" || len(result.Threads) != 1 || !result.Threads[0].Pinned {
		t.Fatal("save")
	}
	call(save, 409)
	if call(read, 200).Threads[0].Draft != "not public" {
		t.Fatal("restore")
	}
	dir, _ := api.nknChatDirectory()
	files, _ := filepath.Glob(filepath.Join(dir, "preferences-*"))
	if len(files) != 1 {
		t.Fatal("file")
	}
	raw, e := os.ReadFile(files[0])
	if e != nil || bytes.Contains(raw, []byte("not public")) {
		t.Fatal("plaintext")
	}
	p.UserID = "other"
	if len(call(read, 200).Threads) != 0 {
		t.Fatal("leaked")
	}
	call(save, 200)
	if e := os.WriteFile(files[0], []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	p.UserID = "user1"
	call(read, 503)
	call(save, 503)
}

func TestChatNoticesNoContent(t *testing.T) {
	testChatStore(t)
	nknChatMessages.mem = []nknChatMessage{{Dir: "in", Peer: "alice", ID: "same", Text: "secret"}, {Dir: "in", Peer: "bob", ID: "same", Text: "secret"}, {Dir: "out", Peer: "eve", ID: "other"}}
	rows := chatNotices()
	b, _ := json.Marshal(rows)
	if len(rows) != 2 || rows[0].ID == rows[1].ID || rows[1].ID != chatNoticeID(nknChatMessages.mem[0]) || bytes.Contains(b, []byte("secret")) || bytes.Contains(b, []byte("alice")) {
		t.Fatal("notice privacy")
	}
}

func TestChatEncryptedMediaRoundTrip(t *testing.T) {
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	for kind, b := range map[string][]byte{"image/png": img.Bytes(), "audio/ogg": []byte("OggS OpusHead test"), "application/octet-stream": bytes.Repeat([]byte{5}, chatFileLimit)} {
		t.Run(kind, func(t *testing.T) {
			dir := testChatStore(t)
			now := time.Now()
			m := nknChatMessage{Ts: now.Unix(), Dir: "out", ID: "id", Peer: "peer", Text: "> quote", Status: "queued", Owner: "me"}
			file := &chatUpload{Name: "data", Data: b}
			if err := persistChat(m, file); err != nil {
				t.Fatal(err)
			}
			msg, ok := nextQueued()
			if !ok || msg.File.MIME != kind {
				t.Fatal("attachment lost")
			}
			called := false
			err := dispatchChat(msg, "me", now, func(peer string, body []byte) error {
				called = true
				var wire nknChatEnvelope
				if peer != "peer" || json.Unmarshal(body, &wire) != nil || wire.Type != chatMediaType || wire.File == nil || !bytes.Equal(wire.File.Data, b) || wire.Text != m.Text {
					t.Fatal("bad wire data")
				}
				if (&API{}).receiveNKNChat(&nkn.Message{Src: "peer", Data: body, Encrypted: false}) {
					t.Fatal("accepted cleartext")
				}
				// No data directory, server secrets or NKN client are available
				// to this receiver. Only the local test history can be updated.
				if !(&API{}).receiveNKNChat(&nkn.Message{Src: "sender", Data: body, Encrypted: true}) || len(nknChatMessages.mem) != 2 {
					t.Fatal("encrypted media rejected")
				}
				received := nknChatMessages.mem[1]
				if received.Dir != "in" || received.File == nil || received.File.MIME != kind {
					t.Fatal("bad incoming attachment")
				}
				if got, err := readChatFile(dir, received.File); err != nil || !bytes.Equal(got, b) {
					t.Fatal("incoming body changed")
				}
				return nil
			})
			if err != nil || !called {
				t.Fatal("not dispatched")
			}
			m.ID = "tampered"
			if err := persistChat(m, file); err != nil {
				t.Fatal(err)
			}
			msg, _ = nextQueued()
			if err := os.WriteFile(mediaPath(dir, msg.File.Ref), make([]byte, len(b)), 0600); err != nil {
				t.Fatal(err)
			}
			if err := dispatchChat(msg, "me", now, func(string, []byte) error { t.Fatal("corrupted attachment sent"); return nil }); err != nil {
				t.Fatal(err)
			}
			if _, ok := nextQueued(); ok {
				t.Fatal("corrupt item blocks queue")
			}
		})
	}
}
