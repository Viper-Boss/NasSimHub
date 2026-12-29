package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type hubDocument struct {
	ApprovedBy string          `json:"approvedBy,omitempty"`
	Transfer   *simTransfer    `json:"transfer,omitempty"`
	Revision   int64           `json:"revision"`
	Value      json.RawMessage `json:"value"`
}

type hubOptions struct {
	approvedBy      string
	Screening       screeningRules `json:"screening"`
	Mailbox         bool           `json:"mailbox"`
	VoiceNotify     bool           `json:"voiceNotify"`
	LocalVoiceASR   bool           `json:"localVoiceASR"`
	Maintenance     bool           `json:"maintenance"`
	MaintenanceFrom string         `json:"maintenanceFrom"`
	MaintenanceTo   string         `json:"maintenanceTo"`
	Fallback        string         `json:"fallback"`
	Enabled         bool           `json:"enabled"`
	Temp            int            `json:"temp"`
	RAM             int            `json:"ram"`
	Disk            int            `json:"disk"`
	Channel         string         `json:"channel"`
	Daily           bool           `json:"daily"`
	Heartbeat       bool           `json:"heartbeat"`
	Repair          int            `json:"repair"`
	Backup          bool           `json:"backup"`
	BackupAt        string         `json:"backupAt"`
	Incremental     bool           `json:"incremental"`
	DrillDays       int            `json:"drillDays"`
	Recordings      bool           `json:"recordings"`
	Keep            int            `json:"keep"`
	Quiet           bool           `json:"quiet"`
	From            int            `json:"from"`
	To              int            `json:"to"`
	Zone            string         `json:"zone"`
	VIP             []string       `json:"vip"`
	Filter          bool           `json:"filter"`
	Deny            []string       `json:"deny"`
	Assistant       bool           `json:"assistant"`
	UnknownOnly     bool           `json:"unknownOnly"`
	Delay           int            `json:"delay"`
	Duration        int            `json:"duration"`
	Greeting        string         `json:"greeting"`
	PushSummary     bool           `json:"pushSummary"`
	ClipDays        int            `json:"clipDays"`
	LogDays         int            `json:"logDays"`
}

func hubDefaults() hubOptions {
	return hubOptions{MaintenanceFrom: "03:00", MaintenanceTo: "05:00", Enabled: true, Temp: 80, RAM: 90, Disk: 90, Keep: 3, Zone: "Asia/Shanghai", From: 23, To: 7, Delay: 20, Duration: 120, Greeting: "您好，机主暂时不方便接听，请说明来意和回电时间。", VIP: []string{}, Deny: []string{}, UnknownOnly: true}
}
func hubParse(data []byte) (hubOptions, error) {
	v := hubDefaults()
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return v, err
	}
	if v.ClipDays < 0 || v.ClipDays > 3650 || v.LogDays < 0 || v.LogDays > 3650 {
		return v, errors.New("invalid retention period")
	}
	if v.Mailbox && v.Assistant || v.VoiceNotify && v.Channel == "" || v.LocalVoiceASR && !v.Mailbox || !v.validWindow() || v.Temp < 40 || v.Temp > 110 || v.RAM < 50 || v.RAM > 99 || v.Disk < 50 || v.Disk > 99 || v.Repair < 0 || v.Repair > 3 || v.Keep < 1 || v.Keep > 10 || v.From < 0 || v.From > 23 || v.To < 0 || v.To > 23 || v.Quiet && v.To == v.From || v.Delay < 5 || v.Delay > 60 || v.Duration < 30 || v.Duration > 300 || len(v.Greeting) > 900 || len(v.Greeting) == 0 || len(v.Zone) > 80 || v.Zone == "" || len(v.VIP)+len(v.Deny) > 200 || len(v.Channel) > 64 || (v.PushSummary || v.Daily) && v.Channel == "" {
		return v, errors.New("invalid hub settings")
	}
	if _, err := time.LoadLocation(v.Zone); err != nil {
		return v, err
	}
	if !v.Screening.valid() {
		return v, errors.New("invalid screening rules")
	}
	if _, err := time.Parse("15:04", v.BackupAt); (v.BackupAt != "" && (len(v.BackupAt) != 5 || err != nil)) || v.DrillDays < 0 || v.DrillDays > 30 {
		return v, errors.New("invalid backup schedule")
	}
	seen := map[string]bool{}
	for _, p := range append(append([]string{}, v.VIP...), v.Deny...) {
		n := hubPhone(p)
		if !homeSIMPhone.MatchString(p) || seen[n] {
			return v, errors.New("invalid list")
		}
		seen[n] = true
	}
	return v, nil
}

type hubRuntime struct {
	customGreeting []byte
	carrier        sync.Mutex
	upgrades       upgradeLog
	mu             sync.Mutex
	fleet          sync.Mutex
	fs             sync.Mutex
	save           sync.Mutex
	options        hubOptions
	journal        hubJournal
	busy           bool
	ready          bool
	spacePlan      *spacePlan
	dir            string
	inbox          sync.Mutex
	recordings     string
	greeting       []byte
	greetingText   string
	failures       map[string]int
	jobs           map[string]bool
}

// Keep request values out of filesystem paths, including for internal callers.
func hubFile(key string) string {
	switch key {
	case "ops":
		return "hub-ops.json"
	case "sim-assets":
		return "hub-sim-assets.json"
	default:
		return ""
	}
}

func (api *API) hubRead(key string) (hubDocument, error) {
	var out hubDocument
	d, ok := api.homeSIMDataDirectory()
	if !ok {
		return out, errors.New("storage unavailable")
	}
	if hubFile(key) == "" {
		return out, errors.New("unknown key")
	}
	b, e := os.ReadFile(filepath.Join(d, hubFile(key)))
	if os.IsNotExist(e) {
		return out, nil
	}
	if e != nil {
		return out, e
	}
	e = json.Unmarshal(b, &out)
	if e == nil && (out.Revision < 1 || len(out.Value) == 0 || out.Value[0] != '{') {
		e = errors.New("invalid document")
	}
	return out, e
}
func (api *API) hubData(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("key")
	if hubFile(key) == "" {
		writeError(w, 400, "invalid_argument", "不支持的配置", "key")
		return
	}
	if r.Method != "GET" && r.Method != "PUT" {
		w.Header().Set("Allow", "GET, PUT")
		writeError(w, 405, "method_not_allowed", "仅支持 GET 和 PUT", "")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	var next hubDocument
	var opts hubOptions
	if r.Method == "PUT" {
		if !decodeJSONBodyWithLimit(w, r, &next, (1<<20)+1024) {
			return
		}
		next.ApprovedBy = ""
		if len(next.Value) == 0 || len(next.Value) > 1<<20 || next.Value[0] != '{' {
			writeError(w, 400, "invalid_argument", "请输入有效的配置对象", "value")
			return
		}
		if key == "sim-assets" {
			var book struct{ Cards []hubSIM }
			if json.Unmarshal(next.Value, &book) != nil || len(book.Cards) > 512 {
				writeError(w, 400, "invalid_argument", "请检查 SIM 档案数据", "value")
				return
			}
			seen := map[string]bool{}
			for _, c := range book.Cards {
				if c.ID == "" || seen[c.ID] || !c.validRoute() {
					writeError(w, 400, "invalid_argument", "请核对 SIM 档案和选路规则", "value")
					return
				}
				seen[c.ID] = true
				if !c.validRenewals() {
					writeError(w, 400, "invalid_argument", "请核对保号周期和重计日期", "value")
					return
				}
				if (c.QuietStart == nil) != (c.QuietEnd == nil) || (c.QuietStart != nil && (*c.QuietStart < 0 || *c.QuietStart > 23 || *c.QuietEnd < 0 || *c.QuietEnd > 23 || *c.QuietStart == *c.QuietEnd)) {
					writeError(w, 400, "invalid_argument", "请检查静默时段", "value")
					return
				}
			}
		}
		if key == "ops" {
			v, err := hubParse(next.Value)
			if err != nil {
				writeError(w, 400, "invalid_argument", "检查时区、时间、号码、推送渠道或阈值", "value")
				return
			}
			opts = v
			if opts.Assistant || opts.Screening.Lookup {
				opts.approvedBy = api.callApprover(r.Context())
				if opts.approvedBy == "" {
					writeError(w, 403, "permission_denied", "请先在 AI 隐私设置中授权线路", "")
					return
				}
				next.ApprovedBy = opts.approvedBy
			}
			if opts.Mailbox {
				api.hub.mu.Lock()
				available := len(api.hub.customGreeting) > 0
				api.hub.mu.Unlock()
				if !available || api.settingsSecrets == nil || opts.LocalVoiceASR && localRecordingBase() == "" {
					writeError(w, 409, "not_configured", "请先上传问候语并检查本地转写服务", "")
					return
				}
			}
			if opts.Assistant && !api.assistantReady() {
				writeError(w, 409, "not_configured", "请先在本机配置问候语合成与转写服务", "")
				return
			}
			if opts.Screening.Lookup && spamProvider() == "" {
				writeError(w, 409, "not_configured", "请先在服务器配置来电识别服务", "")
				return
			}
			if opts.Heartbeat && hubHeartbeatURL() == "" {
				writeError(w, 409, "not_configured", "请先在服务器配置外部心跳地址", "")
				return
			}
			if opts.Fallback != "" && (opts.Channel == "" || opts.Channel == opts.Fallback || api.hubChannel(opts.Fallback) == nil) {
				writeError(w, 409, "invalid_channel", "备用渠道须启用并与主渠道不同", "fallback")
				return
			}
			if opts.Channel != "" && api.hubChannel(opts.Channel) == nil {
				writeError(w, 409, "invalid_channel", "通知目标已停用或移除", "channel")
				return
			}
		}
	}
	h := &api.hub
	h.fs.Lock()
	defer h.fs.Unlock()
	cur, err := api.hubRead(key)
	if err != nil {
		writeError(w, 503, "store_unavailable", "配置不可读，已阻止覆盖", "")
		return
	}
	if r.Method == "GET" {
		cur.ApprovedBy = ""
		if key == "ops" && cur.Revision == 0 {
			cur.Value, _ = json.Marshal(hubDefaults())
		}
		writeJSON(w, 200, cur)
		return
	}
	if next.Revision != cur.Revision {
		writeError(w, 409, "revision_conflict", "配置已在别处修改，请刷新后重新保存", "revision")
		return
	}
	next.Revision++
	d, available := api.homeSIMDataDirectory()
	if next.Transfer != nil {
		move := *next.Transfer
		next.Transfer = nil
		if !available || key != "sim-assets" || api.moveSIM(r.Context(), move, cur, next, filepath.Join(d, hubFile(key))) != nil {
			writeError(w, 409, "transfer_conflict", "请核对目标线路、SIM 身份、转发规则或设备状态后重试", "transfer")
			return
		}
	} else if !available || writeHomeSIMJSON(filepath.Join(d, hubFile(key)), next) != nil {
		writeError(w, 503, "save_failed", "保存失败，请检查磁盘", "")
		return
	}
	if key == "ops" {
		h.mu.Lock()
		h.options = opts
		if !opts.Assistant || h.greetingText != opts.Greeting {
			h.greeting = nil
			h.greetingText = ""
		}
		h.mu.Unlock()
	}
	next.ApprovedBy = ""
	writeJSON(w, 200, next)
}

func (api *API) StartHub(ctx context.Context, recordings string) {
	d, ok := api.homeSIMDataDirectory()
	if !ok {
		return
	}
	h := &api.hub
	h.mu.Lock()
	if h.ready {
		h.mu.Unlock()
		return
	}
	h.dir = d
	h.recordings = recordings
	h.jobs = map[string]bool{}
	h.failures = map[string]int{}
	h.options = hubDefaults()
	data, err := api.hubRead("ops")
	if err == nil && data.Revision > 0 {
		var opt hubOptions
		opt, err = hubParse(data.Value)
		if err == nil {
			opt.approvedBy = data.ApprovedBy
			h.options = opt
		}
	}
	if wav, readErr := api.readVoice(greetingID); readErr == nil {
		h.customGreeting, _ = greetingPCM(wav)
	}
	h.load()
	if err != nil {
		h.options.Enabled = false
	}
	h.upgrades.open(d)
	h.ready = true
	h.mu.Unlock()
	if err != nil {
		h.event("warning", "配置读取失败，自动化已暂停")
	}
	api.startAutoUpdate(ctx)
	go api.watchCarrierQueries(ctx)
	go api.watchUpgrades(ctx)
	go api.hubWatch(ctx)
	go api.dailyReports(ctx)
	go api.watchBackupSchedule(ctx)
	go api.hubCalls(ctx)
}
func (h *hubRuntime) config() hubOptions { h.mu.Lock(); defer h.mu.Unlock(); return h.options }
func (api *API) hubStatus(w http.ResponseWriter, r *http.Request) {
	h := &api.hub
	w.Header().Set("Cache-Control", "no-store")
	h.mu.Lock()
	public := h.journal
	public.Identities = nil
	public.ForwardSeen = nil
	public.Pending = nil
	snapshot, _ := json.Marshal(public)
	state := map[string]any{"greetingReady": len(h.customGreeting) > 0, "localVoiceReady": localRecordingBase() != "" && api.settingsSecrets != nil, "ready": h.ready, "assistantReady": hubAIReady(), "voiceReady": len(h.greeting) > 0, "heartbeatReady": hubHeartbeatURL() != "", "busy": h.busy, "journal": json.RawMessage(snapshot)}
	h.mu.Unlock()
	backups := h.archives()
	state["backups"] = backups
	state["backupSummary"] = h.backupSummary(backups)
	state["localRecordingReady"] = localRecordingBase() != "" && api.recordings != nil && api.settingsSecrets != nil
	state["inbox"] = api.visibleInbox(r.Context())
	state["localAssistantReady"] = api.assistantReady()
	state["spamLookupReady"] = spamProvider() != ""
	state["callConsent"] = api.callApprover(r.Context()) != ""
	writeJSON(w, 200, state)
}
func (api *API) hubAction(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Action  string `json:"action"`
		Name    string `json:"name,omitempty"`
		Confirm bool   `json:"confirm,omitempty"`
	}
	if !decodeJSONBody(w, r, &input) {
		return
	}
	h := &api.hub
	switch input.Action {
	case "backup":
		h.mu.Lock()
		if h.busy || !h.ready {
			h.mu.Unlock()
			writeError(w, 409, "busy", "任务运行中或存储尚未就绪", "")
			return
		}
		h.busy = true
		h.mu.Unlock()
		if err := api.hubBackup(r.Context()); err != nil {
			writeError(w, 503, "backup_failed", "备份失败，请查看运维时间线", "")
			return
		}
	case "verify-backup":
		report, err := api.hubVerifyBackup(r.Context(), input.Name)
		if errors.Is(err, errHubBackupBusy) {
			writeError(w, 409, "busy", "任务运行中或存储尚未就绪", "")
			return
		}
		if err != nil {
			writeError(w, 400, "backup_verify_failed", "备份校验失败，请检查归档完整性或版本兼容性", "name")
			return
		}
		writeJSON(w, 200, report)
		return
	case "diagnose", "inspect":
		w.Header().Set("Cache-Control", "no-store")
		api.hubDiagnose(w, r, input.Action == "inspect")
		return
	case "space-preview", "space-clean":
		api.spaceAction(w, r, input.Action, input.Name, input.Confirm)
		return
	case "read":
		h.mu.Lock()
		h.journal.ReadAt = time.Now().UnixMilli()
		h.mu.Unlock()
		h.persist()
	case "clear-inbox":
		if err := api.removeMatchingNotes(api.noteAccess(r.Context())); err != nil {
			writeError(w, 503, "store_error", "清空留言失败", "")
			return
		}
	default:
		writeError(w, 400, "invalid_argument", "未知操作", "action")
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
