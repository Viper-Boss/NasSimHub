package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChatReceiptPeerAndHistory(t *testing.T) {
	dir := t.TempDir()
	oldDir, oldMem, oldRev := apiChatDir, nknChatMessages.mem, nknChatMessages.revision
	apiChatDir = func() (string, bool) { return dir, true }
	nknChatMessages.mem = nil
	defer func() { apiChatDir = oldDir; nknChatMessages.mem = oldMem; nknChatMessages.revision = oldRev }()
	appendNKNChatMessage(nknChatMessage{Ts: 1, Dir: "in", Peer: "older", Text: "keep me"})
	for i := 0; i < nknChatHistoryRead; i++ {
		appendNKNChatMessage(nknChatMessage{Ts: 2, Dir: "in", Peer: "other", Text: "filler"})
	}
	out := nknChatMessage{Ts: 3, Dir: "out", Peer: "target", Text: "hello", ID: "abc", Status: "sent"}
	appendNKNChatMessage(out)
	appendNKNChatMessage(out)
	rev := nknChatMessages.revision
	markNKNChatDelivered("wrong", "abc")
	if nknChatMessages.revision != rev {
		t.Fatal("wrong peer acknowledged")
	}
	api := &API{}
	read := func() string {
		w := httptest.NewRecorder()
		api.nknChatMessagesHandler(w, httptest.NewRequest("GET", "/?revision="+rev, nil))
		return w.Body.String()
	}
	if !strings.Contains(read(), "\"unchanged\":true") {
		t.Fatal("unchanged snapshot retransmitted")
	}
	markNKNChatDelivered("target", "abc")
	if !strings.Contains(read(), "delivered") {
		t.Fatal("late receipt absent")
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/", strings.NewReader("{\"peer\":\"other\"}"))
	req.Header.Set("Content-Type", "application/json")
	req.ContentLength = -1
	api.nknChatClearHandler(w, req)
	data, err := os.ReadFile(filepath.Join(dir, "messages.jsonl"))
	if err != nil || w.Code != 200 || len(nknChatMessages.mem) != 2 || !strings.Contains(string(data), "keep me") {
		t.Fatal("peer clear lost older history", w.Code, err)
	}
	var m nknChatMessage
	if json.Unmarshal([]byte(strings.Split(string(data), "\n")[1]), &m) != nil || m.Status != "delivered" {
		t.Fatal("receipt not durable")
	}
}
