package httpapi

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/human-agent65535/modemdeck/internal/calllease"
	"github.com/human-agent65535/modemdeck/internal/callmedia"
	"github.com/human-agent65535/modemdeck/internal/communication"
	"github.com/human-agent65535/modemdeck/internal/store"
)

type hubPCM interface {
	AttachPCM(context.Context, string, string) (*callmedia.PCMLink, error)
}

func hubPhone(n string) string {
	n = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(n)
	if strings.HasPrefix(n, "+86") && len(n) == 14 {
		return n[3:]
	}
	if strings.HasPrefix(n, "0086") && len(n) == 15 {
		return n[4:]
	}
	return n
}
func hubMatch(list []string, number string) bool {
	for _, n := range list {
		if hubPhone(n) == hubPhone(number) {
			return true
		}
	}
	return false
}
func hubCallRule(v hubOptions, c store.Call, elapsed time.Duration, ready bool) string {
	if c.ID == "" || c.Phase != "ringing" || c.Direction != "incoming" || c.Multiparty || hubMatch(v.VIP, c.RemoteNumber) {
		return ""
	}
	if v.Filter && hubMatch(v.Deny, c.RemoteNumber) {
		return "reject"
	}
	if v.Assistant && ready && (!v.UnknownOnly || (c.ContactID == "" && c.ContactName == "")) && elapsed >= time.Duration(v.Delay)*time.Second {
		return "answer"
	}
	return ""
}

// Pre-render the disclosure. A missing provider, voice, or lease leaves the
// call ringing. Never take over an active browser or native client session.
func (api *API) hubCalls(ctx context.Context) {
	if api.communications == nil || api.callLeases == nil {
		return
	}
	h := &api.hub
	var nextSpeech time.Time
	first := map[string]time.Time{}
	handled := map[string]bool{}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			opt := h.config()
			if !opt.Assistant && !opt.Filter {
				clear(first)
				clear(handled)
				continue
			}
			h.mu.Lock()
			greeting := h.greeting
			if opt.Assistant && len(greeting) == 0 && !h.jobs["speech"] && now.After(nextSpeech) && hubAIReady() && api.settingsSecrets != nil {
				nextSpeech = now.Add(2 * time.Minute)
				h.jobs["speech"] = true
				go func(text string) {
					audio, e := hubSpeech(ctx, text)
					h.mu.Lock()
					delete(h.jobs, "speech")
					if h.options.Assistant && text == h.options.Greeting && e == nil {
						h.greetingText = text
						h.greeting = audio
					}
					h.mu.Unlock()
					if e != nil {
						h.event("warning", "问候语生成失败，已保留人工接听")
					}
				}(opt.Greeting)
			}
			h.mu.Unlock()
			if !opt.Filter && len(greeting) == 0 {
				continue
			}
			limit, cancel := context.WithTimeout(ctx, 2*time.Second)
			active, e := api.communications.ActiveCalls(limit)
			cancel()
			if e != nil {
				continue
			}
			current := map[string]bool{}
			for _, call := range active {
				if call.Direction != "incoming" || call.Phase != "ringing" {
					continue
				}
				current[call.ID] = true
				if handled[call.ID] {
					continue
				}
				if first[call.ID].IsZero() {
					first[call.ID] = now
				}
				action := hubCallRule(opt, call, now.Sub(first[call.ID]), len(greeting) > 0)
				if action == "" || (action == "answer" && api.pausedForLine(call.LineID, true, now)) {
					continue
				}
				handled[call.ID] = true
				go api.hubHandleCall(ctx, call, action, greeting, opt)
			}
			for id := range first {
				if !current[id] {
					delete(first, id)
					delete(handled, id)
				}
			}
		}
	}
}
func (api *API) hubHandleCall(ctx context.Context, c store.Call, action string, greeting []byte, opt hubOptions) {
	h := &api.hub
	media, hasPCM := api.callMedia.(hubPCM)
	check, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	if action == "answer" {
		if !hasPCM || !hubAIReady() || api.settingsSecrets == nil || len(greeting) == 0 {
			return
		}
		status, e := api.communications.Status(check)
		if e != nil || !status.Connected {
			return
		}
		ok := false
		for _, line := range status.Lines {
			if line.ID == c.LineID && line.Capabilities.Media && line.Capabilities.AnswerCall && line.Capabilities.HangupCall {
				ok = true
			}
		}
		if !ok {
			h.event("warning", "当前线路不具备完整语音能力，已保留人工接听")
			return
		}
	}
	active, err := api.communications.ActiveCalls(check)
	if err != nil {
		return
	}
	valid := false
	live := h.config()
	for _, a := range active {
		if a.ID == c.ID && a.LineID == c.LineID && hubCallRule(live, a, time.Second*time.Duration(opt.Delay), len(greeting) > 0) == action {
			valid = true
		}
	}
	if !valid || live.Greeting != opt.Greeting || (action == "answer" && api.pausedForLine(c.LineID, true, time.Now())) {
		return
	}
	owner := calllease.Owner{HolderID: "assistant-" + uuid.NewString(), SubjectID: "nas-assistant"}
	if _, err = api.callLeases.ClaimFor(check, c.ID, owner); err != nil {
		return
	}
	api.publishLiveState()
	control := func(ctx context.Context, action string) error {
		if err := api.callLeases.Require(ctx, c.ID, owner.HolderID); err != nil {
			return err
		}
		_, e := api.communications.CallAction(ctx, communication.CallActionInput{CallID: c.ID, Action: action, RequestID: reservedInternalRequestIDPrefix + "hub_" + uuid.NewString(), RequestScope: owner.HolderID})
		return e
	}
	if e := control(check, action); e != nil {
		h.event("warning", "来电自动处理失败，请检查通话记录")
		return
	}
	if action == "reject" {
		h.event("info", "已请求拒接黑名单来电")
		return
	}
	h.event("info", "电话秘书已请求接听来电")
	samples, rate := api.hubCapture(ctx, media, c.ID, owner.HolderID, opt, greeting)
	finish, stop := context.WithTimeout(context.Background(), 5*time.Second)
	_ = control(finish, "hangup")
	stop()
	if len(samples) < rate || rate == 0 {
		h.event("warning", "留言为空或音频不可用，未发送转写请求")
		return
	}
	if !h.config().Assistant {
		return
	}
	note, e := hubAnalyze(ctx, c.ID, "来电留言", "message.wav", hubWave(rate, samples))
	if e != nil {
		h.event("warning", "语音服务未能转写来电留言")
		return
	}
	if api.saveNote(note) != nil {
		h.event("warning", "语音留言保存失败")
		return
	}
	h.event("ok", "新来电留言已转写")
	live = h.config()
	if opt.PushSummary && live.Assistant && live.PushSummary && live.Channel == opt.Channel && note.Summary != "" && !live.quiet(time.Now()) {
		api.hubPush(ctx, opt.Channel, "NasSimHub 来电摘要", note.Summary)
	}
}
func (api *API) hubCapture(ctx context.Context, media hubPCM, id, owner string, opt hubOptions, speech []byte) ([]byte, int) {
	deadline, cancel := context.WithTimeout(ctx, time.Duration(opt.Duration)*time.Second)
	defer cancel()
	start, stop := context.WithTimeout(deadline, 8*time.Second)
	defer stop()
	var link *callmedia.PCMLink
	for start.Err() == nil {
		if api.callLeases.Require(start, id, owner) != nil {
			return nil, 0
		}
		l, err := media.AttachPCM(start, id, owner)
		if err == nil {
			link = l
			break
		}
		select {
		case <-start.Done():
			return nil, 0
		case <-time.After(350 * time.Millisecond):
		}
	}
	if link == nil {
		return nil, 0
	}
	defer link.Close()
	format := link.Format()
	if format.Validate() != nil {
		return nil, 0
	}
	voice := hubResample(speech, format.SampleRate)
	if len(voice) == 0 {
		return nil, 0
	}
	var out []byte
	renewed := time.Now()
	for deadline.Err() == nil {
		if time.Since(renewed) > 3*time.Second {
			if !api.hub.config().Assistant {
				break
			}
			if _, err := api.callLeases.Renew(deadline, id, owner); err != nil {
				break
			}
			renewed = time.Now()
		}
		read, release := context.WithTimeout(deadline, 2500*time.Millisecond)
		data, e := link.ReadDownlink(read)
		release()
		if e != nil {
			if errors.Is(e, context.DeadlineExceeded) && deadline.Err() == nil {
				api.hub.event("warning", "语音流中断，已结束自动接听")
			}
			break
		}
		if len(voice) > 0 {
			frame := make([]byte, format.FrameBytes())
			n := copy(frame, voice)
			sent, e := link.WriteUplink(frame)
			if e != nil {
				break
			}
			if sent {
				voice = voice[n:]
			}
		} else if len(out) < format.SampleRate*2*opt.Duration {
			out = append(out, data...)
		}
	}
	return out, format.SampleRate
}
