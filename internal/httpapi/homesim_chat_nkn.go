package httpapi

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	nkn "github.com/nknorg/nkn-sdk-go"
)

// NKN text chat ("nMobile" entry): messages between this gateway's NKN
// identity and peer NKN addresses. Everything is stored locally on the NAS
// as JSONL; nothing leaves the box except the encrypted NKN transport itself.
// The chat protocol is a plain JSON envelope over the existing encrypted
// NKN session; unknown message types are ignored by the receiver.

const (
	nknChatType        = "homesim.chat.v1"
	nknChatAckType     = "homesim.chat.ack.v1"
	nknChatMaxText     = 2000
	nknChatMaxPayload  = 4096
	nknChatHistoryRead = 500
)

type nknChatEnvelope struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
	ID   string `json:"id,omitempty"`
}

type nknChatMessage struct {
	Ts     int64  `json:"ts"`
	Dir    string `json:"dir"` // "in" or "out"
	Peer   string `json:"peer"`
	Text   string `json:"text"`
	ID     string `json:"id,omitempty"`
	Status string `json:"status,omitempty"` // out only: "sent" -> "delivered"
}

type nknChatStore struct {
	mu       sync.Mutex
	mem      []nknChatMessage
	revision string
}

var nknChatMessages nknChatStore

func (api *API) nknChatDirectory() (string, bool) {
	dir, ok := api.homeSIMDataDirectory()
	if !ok {
		return "", false
	}
	path := filepath.Join(dir, "nmobile")
	if err := os.MkdirAll(path, 0o700); err != nil {
		return "", false
	}
	return path, true
}

func appendNKNChatMessage(message nknChatMessage) {
	nknChatMessages.mu.Lock()
	defer nknChatMessages.mu.Unlock()
	if message.ID != "" {
		for _, m := range nknChatMessages.mem {
			if m.Dir == message.Dir && m.Peer == message.Peer && m.ID == message.ID {
				return
			}
		}
	}
	nknChatMessages.revision = nknChatNewID()
	nknChatMessages.mem = append(nknChatMessages.mem, message)
	if len(nknChatMessages.mem) > nknChatHistoryRead {
		nknChatMessages.mem = nknChatMessages.mem[len(nknChatMessages.mem)-nknChatHistoryRead:]
	}
	dir, ok := apiChatDir()
	if !ok {
		return
	}
	data, err := json.Marshal(message)
	if err != nil {
		return
	}
	file, err := os.OpenFile(filepath.Join(dir, "messages.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer file.Close()
	_, _ = file.Write(append(data, '\n'))
}

// apiChatDir is a package-level trampoline because appendNKNChatMessage is
// called from receive paths that carry no *API receiver.
var apiChatDir = func() (string, bool) { return "", false }

func (api *API) initNKNChatStore() {
	nknChatMessages.mu.Lock()
	apiChatDir = api.nknChatDirectory
	nknChatMessages.revision = nknChatNewID()
	defer nknChatMessages.mu.Unlock()
	nknChatMessages.mem = nil
	dir, ok := api.nknChatDirectory()
	if !ok {
		return
	}
	file, err := os.Open(filepath.Join(dir, "messages.jsonl"))
	if err != nil {
		return
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 64*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var message nknChatMessage
		if json.Unmarshal([]byte(line), &message) == nil && message.Text != "" {
			nknChatMessages.mem = append(nknChatMessages.mem, message)
			if len(nknChatMessages.mem) > nknChatHistoryRead {
				nknChatMessages.mem = nknChatMessages.mem[1:]
			}
		}
	}
	if len(nknChatMessages.mem) > nknChatHistoryRead {
		nknChatMessages.mem = nknChatMessages.mem[len(nknChatMessages.mem)-nknChatHistoryRead:]
	}
}

// receiveNKNChat handles one inbound NKN message for the chat feature and
// reports whether it was consumed as chat traffic.
func (api *API) receiveNKNChat(message *nkn.Message) bool {
	if message == nil || !message.Encrypted || len(message.Data) == 0 || len(message.Data) > nknChatMaxPayload {
		return false
	}
	var envelope nknChatEnvelope
	if json.Unmarshal(message.Data, &envelope) != nil {
		return false
	}
	switch envelope.Type {
	case nknChatAckType:
		// Delivery receipts from a peer running NasSimHub: flip matching out
		// messages to "delivered" so the UI can show the double check mark.
		if len(envelope.ID) > 0 {
			markNKNChatDelivered(message.Src, envelope.ID)
		}
		return true
	case nknChatType:
	default:
		return false
	}
	text := strings.TrimSpace(envelope.Text)
	if text == "" || len(text) > nknChatMaxText {
		return true
	}
	id := envelope.ID
	if id == "" {
		id = nknChatNewID()
	}
	appendNKNChatMessage(nknChatMessage{Ts: time.Now().Unix(), Dir: "in", Peer: message.Src, Text: text, ID: id})
	// Best-effort delivery receipt back to the sender so their check marks
	// can turn double. Runs async; failure just means the peer keeps the
	// single tick, which is honest.
	go func(src, ackID string) {
		seed, err := api.managedNKNSeed()
		if err != nil {
			return
		}
		entry, err := api.homeSIMNKNClient(seed)
		if err != nil || entry.client == nil || entry.client.IsClosed() {
			return
		}
		payload, _ := json.Marshal(nknChatEnvelope{Type: nknChatAckType, ID: ackID})
		_, _ = entry.client.Send(nkn.NewStringArray(src), payload, &nkn.MessageConfig{NoReply: true, MaxHoldingSeconds: 600})
	}(message.Src, id)
	return true
}

// The in-memory window only holds the newest messages. A receipt or a
// per-peer clear must not discard older conversations outside that window.
// Caller holds the same lock as append through the atomic replacement.
func changeChatHistory(peer, receipt string) (int, error) {
	dir, ok := apiChatDir()
	if !ok {
		return 0, errors.New("chat storage unavailable")
	}
	target := filepath.Join(dir, "messages.jsonl")
	src, err := os.Open(target)
	if os.IsNotExist(err) && len(nknChatMessages.mem) == 0 {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer src.Close()
	tmp, err := os.CreateTemp(dir, ".chat-*")
	if err != nil {
		return 0, err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	buf := bufio.NewWriter(tmp)
	scanner := bufio.NewScanner(src)
	changed := 0
	var tail []nknChatMessage
	for scanner.Scan() {
		var m nknChatMessage
		line := scanner.Bytes()
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		if err = json.Unmarshal(line, &m); err != nil {
			return 0, err
		}
		if receipt == "" && (peer == "" || m.Peer == peer) {
			changed++
			continue
		}
		if receipt != "" && m.ID == receipt && m.Dir == "out" && m.Peer == peer && m.Status != "delivered" {
			m.Status = "delivered"
			line, err = json.Marshal(m)
			if err != nil {
				return 0, err
			}
			changed++
		}
		if _, err = buf.Write(line); err != nil {
			return 0, err
		}
		if err = buf.WriteByte('\n'); err != nil {
			return 0, err
		}
		tail = append(tail, m)
		if len(tail) > nknChatHistoryRead {
			tail = tail[1:]
		}
	}
	if err = scanner.Err(); err != nil {
		return 0, err
	}
	if changed == 0 {
		return 0, nil
	}
	if err = buf.Flush(); err != nil {
		return 0, err
	}
	if err = tmp.Sync(); err != nil {
		return 0, err
	}
	if err = tmp.Close(); err != nil {
		return 0, err
	}
	if err = os.Rename(tmp.Name(), target); err != nil {
		return 0, err
	}
	nknChatMessages.mem = tail
	nknChatMessages.revision = nknChatNewID()
	return changed, nil
}

func markNKNChatDelivered(peer, id string) {
	if peer == "" || id == "" {
		return
	}
	nknChatMessages.mu.Lock()
	defer nknChatMessages.mu.Unlock()
	for _, m := range nknChatMessages.mem {
		if m.Dir == "out" && m.Peer == peer && m.ID == id && m.Status != "delivered" {
			_, _ = changeChatHistory(peer, id)
			return
		}
	}
}

func (api *API) nknChatMessagesHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeError(w, 405, "method_not_allowed", "仅支持读取", "")
		return
	}
	after := int64(0)
	if raw := r.URL.Query().Get("after"); raw != "" {
		after, _ = strconv.ParseInt(raw, 10, 64)
	}
	nknChatMessages.mu.Lock()
	revision := nknChatMessages.revision
	w.Header().Set("Cache-Control", "no-store")
	if revision != "" && r.URL.Query().Get("revision") == revision {
		nknChatMessages.mu.Unlock()
		writeJSON(w, 200, map[string]any{"unchanged": true, "revision": revision})
		return
	}
	result := make([]nknChatMessage, 0, len(nknChatMessages.mem))
	for _, message := range nknChatMessages.mem {
		if message.Ts > after {
			result = append(result, message)
		}
	}
	nknChatMessages.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"messages": result, "revision": revision})
}

func (api *API) nknChatSendHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeError(w, 405, "method_not_allowed", "仅支持发送", "")
		return
	}
	var input struct {
		To   string `json:"to"`
		Text string `json:"text"`
	}
	if !decodeJSONBody(w, r, &input) {
		return
	}
	input.To = strings.TrimSpace(input.To)
	input.Text = strings.TrimSpace(input.Text)
	if input.To == "" || !strings.Contains(input.To, ".") || len(input.To) > 200 {
		writeError(w, 400, "invalid_peer", "目标 NKN 地址无效", "to")
		return
	}
	if input.Text == "" || len(input.Text) > nknChatMaxText {
		writeError(w, 400, "invalid_text", "消息内容为空或超出长度限制", "text")
		return
	}
	seed, err := api.managedNKNSeed()
	if err != nil {
		writeError(w, 409, "nkn_unavailable", "NKN 网络未连接，无法发送", "")
		return
	}
	client, err := api.homeSIMNKNClient(seed)
	if err != nil {
		writeError(w, 409, "nkn_unavailable", "NKN 网络暂不可达，请稍后重试", "")
		return
	}
	select {
	case <-client.ready:
	case <-time.After(20 * time.Second):
		writeError(w, 409, "nkn_unavailable", "NKN 连接建立超时，请稍后重试", "")
		return
	case <-r.Context().Done():
		return
	}
	if client.err != nil || client.client == nil || client.client.IsClosed() {
		writeError(w, 409, "nkn_unavailable", "NKN 连接不可用，请稍后重试", "")
		return
	}
	messageID := nknChatNewID()
	payload, _ := json.Marshal(nknChatEnvelope{Type: nknChatType, Text: input.Text, ID: messageID})
	if len(payload) > nknChatMaxPayload {
		writeError(w, 400, "invalid_text", "消息编码后过长，请分段发送", "text")
		return
	}
	if _, err := client.client.Send(nkn.NewStringArray(input.To), payload, &nkn.MessageConfig{NoReply: true, MaxHoldingSeconds: 3600}); err != nil {
		writeError(w, 502, "nkn_send_failed", "NKN 发送失败，请稍后重试", "")
		return
	}
	ts := time.Now().Unix()
	appendNKNChatMessage(nknChatMessage{Ts: ts, Dir: "out", Peer: input.To, Text: input.Text, ID: messageID, Status: "sent"})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": messageID, "ts": ts})
}

// nknChatNewID generates a random 16-hex-char message id for delivery receipts.
func nknChatNewID() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(buf)
}

// nknChatClearHandler deletes chat history: with a "peer" body field only the
// conversation with that address is removed, without it everything is cleared.
func (api *API) nknChatClearHandler(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Peer string `json:"peer"`
	}
	if r.ContentLength != 0 {
		if !decodeJSONBody(w, r, &input) {
			return
		}
	}
	input.Peer = strings.TrimSpace(input.Peer)
	nknChatMessages.mu.Lock()
	removed, err := changeChatHistory(input.Peer, "")
	nknChatMessages.mu.Unlock()
	if err != nil {
		writeError(w, 500, "chat_clear_failed", "未能安全清除聊天记录", "")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "removed": removed})
}
