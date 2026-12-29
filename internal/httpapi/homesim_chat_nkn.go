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

// NKN chat ("nMobile" entry): messages between this gateway's NKN
// identity and peer NKN addresses. Everything is stored locally on the NAS
// in JSONL with private attachment files; only encrypted NKN carries messages.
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
	File *chatUpload `json:"file,omitempty"`
	Type string      `json:"type"`
	Text string      `json:"text,omitempty"`
	ID   string      `json:"id,omitempty"`
}

type nknChatMessage struct {
	NoticeID string `json:"notice_id,omitempty"`
	File   *chatFile `json:"file,omitempty"`
	Owner  string    `json:"owner,omitempty"`
	Ts     int64     `json:"ts"`
	Dir    string    `json:"dir"` // "in" or "out"
	Peer   string    `json:"peer"`
	Text   string    `json:"text"`
	ID     string    `json:"id,omitempty"`
	Status string    `json:"status,omitempty"` // queued, unknown, sent, delivered or expired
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

// Preserve the bounded, unsent outbox when newer incoming messages fill the visible window.
func chatTail(items []nknChatMessage) []nknChatMessage {
	if len(items) <= nknChatHistoryRead {
		return items
	}
	pinned := 0
	for i, m := range items {
		if m.Status == "queued" {
			continue
		}
		if m.Dir == "out" && m.Ts > time.Now().Unix()-86400 && pinned < 32 {
			pinned++
			continue
		}
		if i == 0 {
			return items[1:]
		}
		return append(items[:i], items[i+1:]...)
	}
	return items[1:]
}

func persistChat(message nknChatMessage, upload *chatUpload) error {
	nknChatMessages.mu.Lock()
	defer nknChatMessages.mu.Unlock()
	queued := 0
	for _, m := range nknChatMessages.mem {
		if message.ID != "" && m.Dir == message.Dir && m.Peer == message.Peer && m.ID == message.ID {
			if m.Text != message.Text || (m.File == nil) != (upload == nil) {
				return errors.New("message conflict")
			}
			if upload != nil {
				dir, ok := apiChatDir()
				if !ok {
					return os.ErrNotExist
				}
				data, err := readChatFile(dir, m.File)
				if err != nil || m.File.Name != upload.Name || !bytes.Equal(data, upload.Data) {
					return errors.New("attachment conflict")
				}
			}
			return nil
		}
		if m.Status == "queued" {
			queued++
		}
	}
	if message.Status == "queued" && queued >= 32 {
		return errors.New("outbox full")
	}
	dir, ok := apiChatDir()
	if !ok {
		return errors.New("chat storage unavailable")
	}
	if upload != nil {
		file, err := saveChatFile(dir, upload)
		if err != nil {
			return err
		}
		message.File = file
	}
	data, err := json.Marshal(message)
	if err == nil {
		var file *os.File
		file, err = os.OpenFile(filepath.Join(dir, "messages.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
		if err == nil {
			_, err = file.Write(append(data, '\n'))
			if err == nil {
				err = file.Sync()
			}
			_ = file.Close()
		}
	}
	if err != nil {
		if message.File != nil {
			_ = os.Remove(mediaPath(dir, message.File.Ref))
		}
		return err
	}
	nknChatMessages.revision = nknChatNewID()
	nknChatMessages.mem = append(nknChatMessages.mem, message)
	if len(nknChatMessages.mem) > nknChatHistoryRead {
		nknChatMessages.mem = chatTail(nknChatMessages.mem)
	}
	return nil
}

// apiChatDir is a package-level trampoline because persistChat is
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
				nknChatMessages.mem = chatTail(nknChatMessages.mem)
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
	if message == nil || !message.Encrypted || len(message.Data) == 0 || len(message.Data) > chatWireLimit {
		return false
	}
	var envelope nknChatEnvelope
	if json.Unmarshal(message.Data, &envelope) != nil {
		return false
	}
	if len(message.Src) == 0 || len(message.Src) > 200 || len(envelope.ID) > 64 || (envelope.Type != chatMediaType && len(message.Data) > nknChatMaxPayload) {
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
	case chatMediaType:
		if !envelope.File.valid() || envelope.ID == "" {
			return true
		}
	case nknChatType:
		if envelope.File != nil {
			return true
		}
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
	if persistChat(nknChatMessage{Ts: time.Now().Unix(), Dir: "in", Peer: message.Src, Text: text, ID: id}, envelope.File) != nil {
		return true
	}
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
		_, _ = entry.client.Send(nkn.NewStringArray(src), payload, &nkn.MessageConfig{Unencrypted: false, NoReply: true, MaxHoldingSeconds: 86400})
	}(message.Src, id)
	return true
}

// The in-memory window only holds the newest messages. A receipt or a
// per-peer clear must not discard older conversations outside that window.
// Caller holds the same lock as append through the atomic replacement.
func changeChatHistory(peer, receipt string) (int, error) {
	return reviseChatHistory(peer, receipt, "delivered")
}
func reviseChatHistory(peer, receipt, status string) (int, error) {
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
	var remove []string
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
			if m.File != nil {
				remove = append(remove, mediaPath(dir, m.File.Ref))
			}
			changed++
			continue
		}
		if receipt != "" && m.ID == receipt && m.Dir == "out" && m.Peer == peer && m.Status != "delivered" && m.Status != "expired" {
			if status == "delivered" && m.Status == "queued" || (status == "unknown" || status == "expired") && m.Status != "queued" || status == "sent" && m.Status != "unknown" {
				return 0, errors.New("stale status")
			}
			m.Status = status
			if status != "queued" {
				m.Owner = ""
			}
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
			tail = chatTail(tail)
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
	for _, path := range remove {
		if path != "" {
			_ = os.Remove(path)
		}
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
		if m.Dir == "out" && m.Peer == peer && m.ID == id && m.Status != "delivered" && m.Status != "expired" {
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
	if ref := r.URL.Query().Get("attachment"); ref != "" {
		serveChatFile(w, ref)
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
			message.Owner = ""
			message.NoticeID = chatNoticeID(message)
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
		File *chatUpload `json:"file,omitempty"`
		To   string      `json:"to"`
		Text string      `json:"text"`
	}
	if !decodeJSONBodyWithLimit(w, r, &input, chatWireLimit) {
		return
	}
	input.To = strings.TrimSpace(input.To)
	input.Text = strings.TrimSpace(input.Text)
	if !chatAddress.MatchString(input.To) || len(input.To) > 200 {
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
	if input.File != nil && !input.File.valid() {
		writeError(w, 400, "invalid_attachment", "附件无效或超过 256 KiB", "file")
		return
	}
	messageID := nknChatNewID()
	msg := nknChatMessage{Ts: time.Now().Unix(), Dir: "out", ID: messageID, Peer: input.To, Text: input.Text, Owner: nknClientCacheKey(seed), Status: "queued"}
	if _, err := encodeChat(msg, input.File); err != nil {
		writeError(w, 400, "invalid_text", "消息编码后过长，请分段发送", "text")
		return
	}
	if err := persistChat(msg, input.File); err != nil {
		writeError(w, 507, "chat_storage", "发送队列或存储空间不足", "")
		return
	}
	select {
	case chatWake <- struct{}{}:
	default:
	}
	writeJSON(w, 200, map[string]any{"ok": true, "id": msg.ID, "ts": msg.Ts, "status": msg.Status})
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
