package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func testChatStore(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	oldDir, oldMem, oldRev := apiChatDir, nknChatMessages.mem, nknChatMessages.revision
	apiChatDir = func() (string, bool) { return dir, true }
	nknChatMessages.mem = nil
	t.Cleanup(func() { apiChatDir = oldDir; nknChatMessages.mem = oldMem; nknChatMessages.revision = oldRev })
	return dir
}

func TestChatAttachmentQueuedAndConfirmed(t *testing.T) {
	dir := testChatStore(t)
	now := time.Now()
	m := nknChatMessage{Ts: now.Unix(), Dir: "out", Owner: "me", Peer: "receiver", ID: "sample", Text: "voice", Status: "queued"}
	upload := &chatUpload{Name: "voice.ogg", Data: []byte("OggS OpusHead test")}
	if err := persistChat(m, upload); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < nknChatHistoryRead+1; i++ {
		if err := persistChat(nknChatMessage{Dir: "in", Peer: "other", Text: "msg"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	msg, ok := nextQueued()
	if !ok || msg.File == nil || msg.File.MIME != "audio/ogg" {
		t.Fatal("outbox lost")
	}
	markNKNChatDelivered("receiver", "sample")
	if _, ok := nextQueued(); !ok {
		t.Fatal("accepted premature receipt")
	}
	err := dispatchChat(msg, "me", now, func(peer string, b []byte) error {
		var env nknChatEnvelope
		if peer != "receiver" || json.Unmarshal(b, &env) != nil || env.Type != chatMediaType || !bytes.Equal(env.File.Data, upload.Data) {
			t.Fatal("wrong attachment")
		}
		markNKNChatDelivered("other", env.ID)
		if nknChatMessages.mem[0].Status != "unknown" {
			t.Fatal("unrelated receipt")
		}
		markNKNChatDelivered(peer, env.ID)
		return nil
	})
	if err != nil || nknChatMessages.mem[0].Status != "delivered" {
		t.Fatal("early receipt lost", err)
	}
	w := httptest.NewRecorder()
	serveChatFile(w, msg.File.Ref)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	if _, err := changeChatHistory("receiver", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mediaPath(dir, msg.File.Ref)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("attachment not cleared")
	}
}

func TestChatUnknownIsNotReplayed(t *testing.T) {
	testChatStore(t)
	now := time.Now()
	m := nknChatMessage{Ts: now.Unix(), Dir: "out", Owner: "me", Peer: "receiver", ID: "unknown", Text: "text", Status: "queued"}
	if err := persistChat(m, nil); err != nil {
		t.Fatal(err)
	}
	calls := 0
	send := func(_ string, b []byte) error {
		calls++
		var env nknChatEnvelope
		if json.Unmarshal(b, &env) != nil || env.Type != nknChatType || env.File != nil {
			t.Fatal("text protocol changed")
		}
		return errors.New("timeout")
	}
	if dispatchChat(m, "me", now, send) == nil || calls != 1 || nknChatMessages.mem[0].Status != "unknown" {
		t.Fatal("not retained")
	}
	_ = dispatchChat(m, "me", now, send)
	for _, id := range []string{"old", "expired"} {
		m.ID = id
		if err := persistChat(m, nil); err != nil {
			t.Fatal(err)
		}
		if id == "old" {
			_ = dispatchChat(m, "other", now, send)
		} else {
			_ = dispatchChat(m, "me", now.Add(25*time.Hour), send)
		}
	}
	if calls != 1 {
		t.Fatal("replayed")
	}
}

func TestChatAttachmentBoundaries(t *testing.T) {
	for _, name := range []string{"../secret", "a/b", "a\x00", "a\u202eexe", ""} {
		if (&chatUpload{Name: name, Data: []byte{0}}).valid() {
			t.Fatal("bad filename")
		}
	}
	if (&chatUpload{Name: "large", Data: make([]byte, chatFileLimit+1)}).valid() {
		t.Fatal("size")
	}
	if mediaKind([]byte("<svg onload='evil()'/>")) != "application/octet-stream" {
		t.Fatal("active content")
	}
	if mediaPath("dir", "../abc") != "" {
		t.Fatal("traversal")
	}
}
