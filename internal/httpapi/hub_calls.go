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

var hubPhoneSeparators = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "")

func hubPhone(n string) string {
	n = hubPhoneSeparators.Replace(n)
	if strings.HasPrefix(n, "+86") && len(n) == 14 {
		return n[3:]
	}
	if strings.HasPrefix(n, "0086") && len(n) == 15 {
		return n[4:]
	}
	return n
}
func hubMatch(list []string, number string) bool {
	number = hubPhone(number)
	for _, n := range list {
		if hubPhone(n) == number {
			return true
		}
	}
	return false
}
func hubCallRule(v hubOptions, c store.Call, elapsed time.Duration, ready bool) string {
	if !ringCandidate(c) || hubMatch(v.VIP, c.RemoteNumber) {
		return ""
	}
	if _, reject := callerRisk(v, c, ""); reject {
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
	checks := map[string]*callerCheck{}
	clearChecks := func() {
		for id, x := range checks {
			x.reset()
			delete(checks, id)
		}
	}
	defer clearChecks()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			opt := h.config()
			screening := opt.Filter || opt.Screening.Lookup || len(opt.Screening.Directory)+len(opt.Screening.Marks) > 0
			if !opt.answering() && !screening {
				clearChecks()
				clear(first)
				clear(handled)
				continue
			}
			h.mu.Lock()
			greeting := h.greeting
			if opt.Mailbox {
				greeting = h.customGreeting
			}
			if opt.Assistant && len(greeting) == 0 && !h.jobs["speech"] && now.After(nextSpeech) && api.assistantReady() {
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
			if !screening && len(greeting) == 0 {
				clearChecks()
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
				if checks[call.ID] == nil {
					checks[call.ID] = &callerCheck{}
				}
				remote := api.screen(ctx, checks[call.ID], opt, call)
				elapsed := now.Sub(first[call.ID])
				action := homeAnswer(opt, call, elapsed, len(greeting) > 0, api.sipManager.IncomingPlan(call.LineID))
				if _, reject := callerRisk(opt, call, remote); reject {
					action = "reject"
				}
				if action == "" || (action == "answer" && api.pausedForLine(call.LineID, true, now)) {
					continue
				}
				handled[call.ID] = true
				go api.hubHandleCall(ctx, call, action, greeting, opt, elapsed, remote)
			}
			for id := range first {
				if !current[id] {
					if x := checks[id]; x != nil {
						x.reset()
						delete(checks, id)
					}
					delete(first, id)
					delete(handled, id)
				}
			}
		}
	}
}
func (api *API) hubHandleCall(ctx context.Context, c store.Call, action string, greeting []byte, opt hubOptions, elapsed time.Duration, remote string) {
	h := &api.hub
	media, hasPCM := api.callMedia.(hubPCM)
	check, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	if action == "answer" {
		if !hasPCM || opt.Assistant && !api.assistantReady() || api.settingsSecrets == nil || len(greeting) == 0 {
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
	var reason string
	live := h.config()
	if (action == "answer" && opt.Assistant || action == "reject" && spamLabel(remote) != "") && !api.callAuthorized(check, opt.approvedBy, c.LineID) {
		return
	}
	for _, a := range active {
		if a.ID == c.ID && a.LineID == c.LineID && hubPhone(a.RemoteNumber) == hubPhone(c.RemoteNumber) {
			label, reject := callerRisk(live, a, remote)
			reason = label
			valid = action == "reject" && reject || action == "answer" && !reject && homeAnswer(live, a, elapsed, len(greeting) > 0, api.sipManager.IncomingPlan(a.LineID)) == action
			break
		}
	}
	if !valid || live.Assistant != opt.Assistant || live.Mailbox != opt.Mailbox || live.LocalVoiceASR != opt.LocalVoiceASR || live.Greeting != opt.Greeting || (action == "answer" && api.pausedForLine(c.LineID, true, time.Now())) {
		return
	}
	// The same greeting, pause rules and exclusive lease cover both the
	// administrator inbox and delegated per-SIM family mailboxes.
	var revision string
	if action == "answer" && opt.Mailbox {
		if repo, ok := api.repository.(familyMailboxStore); ok {
			revision, err = repo.ActiveMailbox(check, c.LineID)
			if err != nil {
				h.event("warning", "家庭信箱已满或收件人失去授权，保留人工接听")
				return
			}
		}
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
		h.event("info", screeningEvent(c.RemoteNumber, reason, true))
		return
	}
	h.event("info", "电话秘书已请求接听来电")
	var transfer assistantTransfer
	samples, rate := api.hubCapture(ctx, media, c, owner, opt, greeting, &transfer)
	if transfer.taken.Load() {
		h.event("info", "管理员已接管通话，电话助理已停止录音")
		api.publishLiveState()
		return
	}
	finish, stop := context.WithTimeout(context.Background(), 5*time.Second)
	_ = control(finish, "hangup")
	stop()
	if len(samples) < rate || rate == 0 {
		h.event("warning", "留言为空或音频不可用，未发送转写请求")
		return
	}
	if !h.config().answering() {
		return
	}
	if revision != "" {
		if !h.config().Mailbox || api.deliverFamilyNote(ctx, c.LineID, revision, hubWave(rate, samples)) != nil {
			h.event("warning", "家庭留言未保存，请核对信箱容量、收件人及线路权限")
		} else {
			h.event("ok", "家庭留言已保存")
		}
		return
	}
	api.storeVoicemail(ctx, c.ID, c.LineID, hubWave(rate, samples), opt)
}
func (api *API) hubCapture(ctx context.Context, media hubPCM, c store.Call, holder calllease.Owner, opt hubOptions, speech []byte, transfer *assistantTransfer) ([]byte, int) {
	id, owner := c.ID, holder.HolderID
	start, stop := context.WithTimeout(ctx, 8*time.Second)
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
	if opt.Assistant {
		defer api.offerAssistant(ctx, id, c.LineID, holder, transfer)()
	}
	keep := func(live context.Context) bool {
		if opt.Assistant && !api.callAuthorized(live, opt.approvedBy, c.LineID) {
			return false
		}
		if v := api.hub.config(); !v.answering() || v.Mailbox != opt.Mailbox || v.Assistant != opt.Assistant {
			return false
		}
		_, err := api.callLeases.Renew(live, id, owner)
		return err == nil
	}
	return api.recordAfterGreeting(ctx, link, format, voice, opt.Duration, keep), format.SampleRate
}

type voicemailStream interface {
	ReadDownlink(context.Context) ([]byte, error)
	WriteUplink([]byte) (bool, error)
}

// The configured duration belongs to the caller's message. Negotiation and
// greeting playback have separate limits. Backpressure cannot eat recording
// time, replay the accepted part of the greeting, or retain premature audio.
func (api *API) recordAfterGreeting(ctx context.Context, link voicemailStream, format callmedia.PCMFormat, voice []byte, seconds int, keep func(context.Context) bool) []byte {
	if seconds <= 0 || seconds > 300 || len(voice) == 0 || format.Validate() != nil || len(voice) > format.SampleRate*2*25 {
		return nil
	}
	budget := format.SampleRate * 2 * seconds
	intro, cancelIntro := context.WithTimeout(ctx, time.Duration(len(voice))*time.Second/time.Duration(format.SampleRate*2)+5*time.Second)
	defer cancelIntro()
	deadline := intro
	var out []byte
	renewed := time.Time{}
	for deadline.Err() == nil && len(out) < budget {
		if time.Since(renewed) > 3*time.Second {
			if !keep(deadline) {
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
				if len(voice) == 0 {
					cancelIntro()
					record, cancelRecord := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
					defer cancelRecord()
					deadline = record
				}
			}
		} else {
			if len(data) != format.FrameBytes() {
				break
			}
			out = append(out, data[:min(len(data), budget-len(out))]...)
		}
	}
	return out
}
