// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/human-agent65535/modemdeck/internal/siphub"
	"github.com/human-agent65535/modemdeck/internal/store"
)

var errVoice = errors.New("voice clip unavailable")

func (opt hubOptions) answering() bool { return opt.Assistant || opt.Mailbox }

// The per-line choice never enables answering or transcription on its own.
func homeAnswer(opt hubOptions, c store.Call, elapsed time.Duration, prepared bool, p siphub.IncomingPlan) string {
	if action := hubCallRule(opt, c, elapsed, false); action == "reject" {
		return action
	}
	if p.Busy || p.Action == "manual" || !opt.answering() {
		return ""
	}
	delay := time.Duration(opt.Delay) * time.Second
	if p.RingTime > 0 {
		if p.Action == "mailbox" {
			delay = p.RingTime
		} else {
			delay = max(delay, p.RingTime)
		}
	}
	if elapsed < delay {
		return ""
	}
	opt.Assistant = true
	return hubCallRule(opt, c, delay+time.Minute, prepared)
}

// Restrict uploaded prompts to uncompressed mono WAV, strip all metadata
// and normalize once to the 24 kHz PCM input used by the media link.
func greetingPCM(wav []byte) ([]byte, error) {
	if len(wav) < 44 || len(wav) > 2500000 || string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" || uint64(binary.LittleEndian.Uint32(wav[4:]))+8 != uint64(len(wav)) {
		return nil, errVoice
	}
	var audio []byte
	rate := 0
	for b := wav[12:]; len(b) > 0; {
		if len(b) < 8 {
			return nil, errVoice
		}
		size := int64(binary.LittleEndian.Uint32(b[4:]))
		if size+8+size%2 > int64(len(b)) {
			return nil, errVoice
		}
		part := b[8 : 8+size]
		switch string(b[:4]) {
		case "fmt ":
			if rate != 0 || size < 16 || binary.LittleEndian.Uint16(part) != 1 || binary.LittleEndian.Uint16(part[2:]) != 1 || binary.LittleEndian.Uint16(part[12:]) != 2 || binary.LittleEndian.Uint16(part[14:]) != 16 {
				return nil, errVoice
			}
			rate = int(binary.LittleEndian.Uint32(part[4:]))
			if rate != 8000 && rate != 16000 && rate != 24000 && rate != 44100 && rate != 48000 {
				return nil, errVoice
			}
		case "data":
			if audio != nil {
				return nil, errVoice
			}
			audio = part
		}
		b = b[8+size+size%2:]
	}
	if rate == 0 || len(audio) < 2*rate || len(audio) > rate*2*25 || len(audio)%2 != 0 {
		return nil, errVoice
	}
	out := make([]byte, int(int64(len(audio)/2)*24000/int64(rate))*2)
	voiced := 0
	for i := 0; i < len(out)/2; i++ {
		offset := int64(i) * int64(rate)
		a := int(offset / 24000)
		b := min(a+1, len(audio)/2-1)
		fraction := int(offset % 24000)
		left := int(int16(binary.LittleEndian.Uint16(audio[a*2:])))
		right := int(int16(binary.LittleEndian.Uint16(audio[b*2:])))
		v := (left*(24000-fraction) + right*fraction) / 24000
		if v > 64 || v < -64 {
			voiced++
		}
		binary.LittleEndian.PutUint16(out[i*2:], uint16(int16(v)))
	}
	if voiced < 1200 {
		return nil, errVoice
	}
	return out, nil
}

const greetingID = "greeting"

// Only use a fixed prompt name or a server-generated canonical UUID.
// No path component is copied from the HTTP request.
func voiceName(id string) string {
	if id == greetingID {
		return "greeting.json"
	}
	u, err := uuid.Parse(id)
	if err != nil || id != u.String() || u == uuid.Nil {
		return ""
	}
	return u.String() + ".json"
}

// Keep the directory handle for the entire operation. An existing link in
// place of the mailbox must never redirect writes into a different directory.
func (api *API) mailboxRoot(create bool) (*os.Root, error) {
	if api.hub.dir == "" {
		return nil, errVoice
	}
	if create {
		if err := os.MkdirAll(api.hub.dir, 0700); err != nil {
			return nil, err
		}
	}
	base, err := os.OpenRoot(api.hub.dir)
	if err != nil {
		return nil, err
	}
	defer base.Close()
	const sub = "voicemail"
	if create {
		if err = base.Mkdir(sub, 0700); err != nil && !os.IsExist(err) {
			return nil, err
		}
	}
	info, err := base.Lstat(sub)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errVoice
	}
	root, err := base.OpenRoot(sub)
	if err != nil {
		return nil, err
	}
	actual, err := root.Stat(".")
	if err != nil || !os.SameFile(info, actual) {
		root.Close()
		return nil, errVoice
	}
	return root, nil
}

func (api *API) writeVoice(id string, data []byte) error {
	name := voiceName(id)
	if name == "" || api.settingsSecrets == nil || len(data) == 0 || len(data) > 10<<20 {
		return errVoice
	}
	nonce, body, err := api.settingsSecrets.Seal(data, []byte("voice/v1/"+id))
	if err != nil {
		return err
	}
	root, err := api.mailboxRoot(true)
	if err != nil {
		return err
	}
	defer root.Close()
	if st, e := root.Lstat(name); e == nil && !st.Mode().IsRegular() || e != nil && !os.IsNotExist(e) {
		return errVoice
	}
	temp := ".clip-" + uuid.NewString()
	f, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(temp)
	err = json.NewEncoder(f).Encode(hubEnvelope{nonce, body})
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return root.Rename(temp, name)
}

func (api *API) readVoice(id string) ([]byte, error) {
	name := voiceName(id)
	if name == "" || api.settingsSecrets == nil {
		return nil, errVoice
	}
	root, err := api.mailboxRoot(false)
	if err != nil {
		return nil, errVoice
	}
	defer root.Close()
	const maxClip = 15 << 20
	st, err := root.Lstat(name)
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxClip {
		return nil, errVoice
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, errVoice
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(st, actual) || !actual.Mode().IsRegular() {
		return nil, errVoice
	}
	data, err := io.ReadAll(io.LimitReader(f, maxClip+1))
	var enc hubEnvelope
	if err != nil || len(data) > maxClip || json.Unmarshal(data, &enc) != nil {
		return nil, errVoice
	}
	return api.settingsSecrets.Open(enc.Nonce, enc.Payload, []byte("voice/v1/"+id))
}

func (api *API) removeVoice(id string) error {
	name := voiceName(id)
	if name == "" || id == greetingID {
		return errVoice
	}
	root, err := api.mailboxRoot(false)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	st, err := root.Lstat(name)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || !st.Mode().IsRegular() {
		return errVoice
	}
	err = root.Remove(name)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func (api *API) voicemailRequest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req struct {
		Action string `json:"action"`
		ID     string `json:"id"`
		WAV    []byte `json:"wav"`
		Notice bool   `json:"notice"`
	}
	if !decodeJSONBodyWithLimit(w, r, &req, 3500000) {
		return
	}
	h := &api.hub
	if !h.initialized() || api.settingsSecrets == nil {
		writeError(w, 409, "not_ready", "留言存储未就绪", "")
		return
	}
	switch req.Action {
	case "greeting":
		pcm, e := greetingPCM(req.WAV)
		if !req.Notice || e != nil {
			writeError(w, 400, "invalid_audio", "请使用已告知录音的单声道 16 位 PCM WAV，时长 1 至 25 秒", "")
			return
		}
		h.fs.Lock()
		defer h.fs.Unlock()
		if api.writeVoice(greetingID, hubWave(24000, pcm)) != nil {
			writeError(w, 503, "storage_error", "问候语保存失败", "")
			return
		}
		h.mu.Lock()
		h.customGreeting = pcm
		h.mu.Unlock()
	case "listen":
		clip := greetingID
		if req.ID != greetingID {
			found := false
			for _, n := range api.visibleInbox(r.Context()) {
				if n.VoiceID == req.ID && req.ID != "" {
					found = true
					clip = n.VoiceID
					break
				}
			}
			if !found {
				writeError(w, 404, "not_found", "未找到留言", "")
				return
			}
		}
		audio, e := api.readVoice(clip)
		if e != nil {
			writeError(w, 404, "not_found", "音频不存在或无法解密", "")
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(audio)
		return
	case "delete":
		if req.ID == greetingID || req.ID == "" || api.deleteVoiceNote(r.Context(), req.ID) != nil {
			writeError(w, 409, "not_found", "留言不存在或删除失败", "")
			return
		}
	default:
		writeError(w, 400, "invalid_argument", "操作不可用", "")
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
func (api *API) deleteVoiceNote(ctx context.Context, id string) error {
	h := &api.hub
	h.inbox.Lock()
	defer h.inbox.Unlock()
	notes, e := api.readNotes()
	if e != nil {
		return e
	}
	for i, n := range notes {
		if n.VoiceID == id && api.noteAccess(ctx)(n) {
			if voiceName(n.VoiceID) == "" || n.VoiceID == greetingID {
				return errVoice
			}
			if err := api.writeNotesLocked(append(notes[:i], notes[i+1:]...)); err != nil {
				return err
			}
			return api.removeVoice(n.VoiceID)
		}
	}
	return errVoice
}
func (api *API) finishVoice(n hubNote) error {
	api.hub.inbox.Lock()
	defer api.hub.inbox.Unlock()
	notes, err := api.readNotes()
	if err != nil {
		return err
	}
	for i, old := range notes {
		if n.VoiceID != "" && n.VoiceID == old.VoiceID && n.Call == old.Call {
			notes[i] = n
			return api.writeNotesLocked(notes)
		}
	}
	return errVoice
}

func (api *API) storeVoicemail(ctx context.Context, call, line string, wav []byte, opt hubOptions) {
	h := &api.hub
	if opt.Assistant && (!h.config().Assistant || !api.callAuthorized(ctx, opt.approvedBy, line)) {
		return
	}
	id := uuid.NewString()
	n := hubNote{At: time.Now().UnixMilli(), Call: call, VoiceID: id, Source: "来电留言"}
	if opt.Assistant {
		n.Owner, n.Line = opt.approvedBy, line
	}
	if err := api.writeVoice(id, wav); err != nil {
		h.event("warning", "留言音频未能写入，请检查存储")
		return
	}
	if err := api.saveNoteFor(ctx, n); err != nil {
		_ = api.removeVoice(id)
		h.event("warning", "语音留言保存失败")
		return
	}
	h.event("ok", "新语音留言已保存")
	live := h.config()
	if !live.answering() || live.Assistant != opt.Assistant || live.LocalVoiceASR != opt.LocalVoiceASR {
		return
	}
	if opt.Assistant || opt.LocalVoiceASR {
		if opt.Assistant {
			task, done, ok := api.startAI(ctx, opt.approvedBy)
			if !ok {
				h.event("warning", "本机转写繁忙，请收听原始留言")
				return
			}
			defer done()
			ctx = task
			if !api.callAuthorized(ctx, opt.approvedBy, line) {
				return
			}
		}
		h.mu.Lock()
		h.jobs[id] = true
		h.mu.Unlock()
		defer func() { h.mu.Lock(); delete(h.jobs, id); h.mu.Unlock() }()
		result, e := analyzeRecording(ctx, call, n.Source, "message.wav", wav, true)
		if opt.Assistant && (ctx.Err() != nil || !h.config().Assistant || !api.callAuthorized(ctx, opt.approvedBy, line)) {
			return
		}
		if e == nil {
			if opt.Assistant && result.Summary == "" {
				result.Summary = safeBrief(result.Transcript)
			}
			result.VoiceID = id
			result.Owner, result.Line = n.Owner, n.Line
			result.At = n.At
			if api.finishVoice(result) != nil {
				return
			}
			n = result
		} else {
			h.event("warning", "转写未完成，可直接收听原始留言")
		}
	}
	live = h.config()
	if !live.answering() || live.Channel != opt.Channel || opt.Channel == "" {
		return
	}
	if opt.PushSummary && live.PushSummary && opt.Assistant && live.Assistant && !live.quiet(time.Now()) {
		api.hubPush(ctx, opt.Channel, "NasSimHub 来电摘要", assistantNotice(n))
	} else if opt.VoiceNotify && live.VoiceNotify {
		h.enqueueNotice(live, []string{"收到一条新语音留言，请在语音信箱收听。"}, time.Now())
	}
}
