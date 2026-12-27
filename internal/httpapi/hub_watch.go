package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/human-agent65535/modemdeck/internal/agentclient"
	"github.com/human-agent65535/modemdeck/internal/rustsimbt"
	"github.com/human-agent65535/modemdeck/internal/store"
)

type hubEvent struct {
	At    int64  `json:"at"`
	Level string `json:"level"`
	Text  string `json:"text"`
}
type hubSample struct {
	At        int64             `json:"at"`
	Agent     bool              `json:"agent"`
	NKN       string            `json:"nkn"`
	DHT       string            `json:"dht"`
	Peers     int               `json:"peers"`
	Bluetooth string            `json:"bluetooth"`
	Lines     int               `json:"lines"`
	Signals   map[string]uint32 `json:"signals"`
	Temp      *float64          `json:"temp"`
	RAM       *float64          `json:"ram"`
	Disk      *float64          `json:"disk"`
}
type hubJournal struct {
	ForwardSeen        map[string]bool   `json:"forward_seen,omitempty"`
	Pending            []hubNotice       `json:"pending,omitempty"`
	Identities         map[string]string `json:"identities,omitempty"`
	Events             []hubEvent        `json:"events"`
	Samples            []hubSample       `json:"samples"`
	ReadAt             int64             `json:"readAt"`
	LastBackup         int64             `json:"lastBackup"`
	LastBackupFailedAt int64             `json:"lastBackupFailedAt,omitempty"`
	LastBackupError    string            `json:"lastBackupError,omitempty"`
	LastDaily          string            `json:"lastDaily"`
	Beat               int64             `json:"beat"`
	Warnings           map[string]bool   `json:"warnings"`
	Repairs            []int64           `json:"repairs"`
}

func (h *hubRuntime) load() {
	var j hubJournal
	if data, e := os.ReadFile(filepath.Join(h.dir, "hub-events.json")); e == nil && json.Unmarshal(data, &j) == nil {
		h.journal = j
	}
	if h.journal.Warnings == nil {
		h.journal.Warnings = map[string]bool{}
	}
}
func (h *hubRuntime) persist() {
	h.save.Lock()
	defer h.save.Unlock()
	h.mu.Lock()
	b, e := json.Marshal(h.journal)
	dir := h.dir
	h.mu.Unlock()
	if dir != "" && e == nil {
		_ = writeHomeSIMJSON(filepath.Join(dir, "hub-events.json"), json.RawMessage(b))
	}
}
func (h *hubRuntime) event(level, text string) {
	h.mu.Lock()
	h.journal.Events = append([]hubEvent{{time.Now().UnixMilli(), level, text}}, h.journal.Events...)
	if len(h.journal.Events) > 150 {
		h.journal.Events = h.journal.Events[:150]
	}
	h.mu.Unlock()
	h.persist()
}
func hubHeartbeatURL() string {
	s := os.Getenv("NASSIMHUB_HEARTBEAT_URL")
	u, e := url.Parse(s)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return ""
	}
	return s
}
func hubHeartbeat(ctx context.Context) bool {
	r, e := http.NewRequestWithContext(ctx, "GET", hubHeartbeatURL(), nil)
	if e != nil {
		return false
	}
	c := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := c.Do(r)
	if e != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}
func (opt hubOptions) local(t time.Time) time.Time {
	zone, e := time.LoadLocation(opt.Zone)
	if e != nil {
		return t.UTC()
	}
	return t.In(zone)
}
func (opt hubOptions) quiet(now time.Time) bool {
	if !opt.Quiet {
		return false
	}
	hour := opt.local(now).Hour()
	if opt.From > opt.To {
		return hour >= opt.From || hour < opt.To
	}
	return hour >= opt.From && hour < opt.To
}
func (api *API) hubChannel(id string) *homeSIMForwarder {
	if id == "" {
		return nil
	}
	for _, ch := range api.loadHomeSIMForwarderSettings().Forwarders {
		if ch.Enabled && ch.ID == id {
			return &ch
		}
	}
	return nil
}
func (api *API) hubPush(ctx context.Context, id, title, text string) {
	if id == "" {
		return
	}
	ch := api.hubChannel(id)
	if ch == nil {
		api.hub.event("warning", "所选通知渠道不可用")
		return
	}
	limited, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	if api.deliverForwarderMessage(limited, *ch, title, text) != nil {
		api.hub.event("warning", "运维通知或留言推送失败，请检查通知渠道")
	}
}
func (api *API) hubWatch(ctx context.Context) {
	h := &api.hub
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	var count int
	var previous []string
	var lastTry time.Time
	for ctx.Err() == nil {
		now := time.Now()
		opt := h.config()
		if opt.Enabled {
			sample, lines := api.hubSample(ctx)
			h.mu.Lock()
			h.journal.Samples = append(h.journal.Samples, sample)
			if len(h.journal.Samples) > 120 {
				h.journal.Samples = h.journal.Samples[1:]
			}
			day := opt.local(now).Format("2006-01-02")
			report := opt.Daily && opt.local(now).Hour() >= 9 && h.journal.LastDaily != day && !opt.quiet(now)
			if report {
				h.journal.LastDaily = day
			}
			h.mu.Unlock()
			var alerts []string
			check := func(key, desc string, fail bool) {
				h.mu.Lock()
				if fail {
					h.failures[key]++
				} else {
					h.failures[key] = 0
				}
				active := h.journal.Warnings[key]
				limit := 2
				if strings.HasPrefix(key, "carrier:") || strings.HasPrefix(key, "stick-sim:") {
					limit = 1
				}
				change := (!active && h.failures[key] >= limit) || (active && !fail)
				if change {
					h.journal.Warnings[key] = fail
				}
				h.mu.Unlock()
				if change {
					if !fail && strings.HasPrefix(key, "keep") {
						return
					}
					level := "warning"
					if !fail {
						level = "ok"
						desc += " · 已恢复"
					}
					h.event(level, desc)
					alerts = append(alerts, desc)
				}
			}
			// Reuse the NAS notification queue, quiet hours and recovery
			// debounce even when no browser is open. No subscriber data in notices.
			if api.rustTransport != nil {
				nodes := api.rustTransport.List()
				checkStickSIMs(nodes, check)
				checkStickIncidents(nodes, check)
			}
			if desc := api.hubForwardFailures(now); desc != "" {
				h.event("warning", desc)
				alerts = append(alerts, desc)
			}
			check("agent", "主机代理离线", !sample.Agent)
			check("no-lines", "未检测到通信线路", sample.Agent && len(lines) == 0)
			check("network", "NKN 连接异常", sample.NKN == "error")
			check("dht", "DHT 连接异常", sample.DHT == "error" || sample.DHT == "unavailable")
			if sample.Temp != nil {
				check("temperature", "CPU 温度过高", *sample.Temp >= float64(opt.Temp))
			}
			if sample.RAM != nil {
				check("memory", "内存使用率过高", *sample.RAM >= float64(opt.RAM))
			}
			if sample.Disk != nil {
				check("storage", "存储空间不足", *sample.Disk >= float64(opt.Disk))
			}
			if sample.Agent {
				api.checkCarrierEvents(ctx, lines, now, check)
				for _, desc := range h.observeSIM(lines) {
					h.event("warning", desc)
					alerts = append(alerts, desc)
				}
				present := map[string]bool{}
				for i, line := range lines {
					if line.ID == "" {
						continue
					}
					present[line.ID] = true
					reason, repairable := hubLineFault(line)
					description := fmt.Sprintf("线路 %d SIM 或模组异常", i+1)
					if reason != "" {
						description = fmt.Sprintf("线路 %d %s", i+1, reason)
					}
					check("fault:"+line.ID, description, reason != "")
					if reason == "" && line.RegistrationStateKnown {
						disabled := line.RadioDesiredEnabledKnown && !line.RadioDesiredEnabled
						check("registration:"+line.ID, fmt.Sprintf("线路 %d 注册异常", i+1), !disabled && (line.EmergencyOnly || line.RegistrationStateCode == 3 || line.RegistrationStateCode == 0))
					}
					if repairable && opt.Repair > 0 && h.failures["fault:"+line.ID] >= 5 {
						api.hubRepair(ctx, line, opt.Repair)
					}
				}
				for _, id := range previous {
					check("gone:"+id, "已连接的线路离线", !present[id])
				}
				for id := range present {
					if !containsHub(previous, id) {
						previous = append(previous, id)
					}
				}
			}
			if count%3 == 0 {
				if b, e := api.fleetBook(); e == nil && len(b.Peers) > 0 {
					for i, res := range fleetPull(ctx, b.Peers, "") {
						check("peer:"+res.ID, fmt.Sprintf("远端网关 %d 连接失败", i+1), res.Snapshot == nil)
					}
				}
			}
			if count%5 == 0 {
				if wear := emmcWear("/sys/block"); wear != "unknown" {
					check("emmc", "eMMC 寿命预警，请检查备份和存储设备", wear != "normal")
				}
				sub, cancel := context.WithTimeout(ctx, 6*time.Second)
				api.checkSIMs(sub, opt.local(now), check)
				cancel()
			}
			if opt.Heartbeat {
				ok := hubHeartbeat(ctx)
				if ok {
					h.mu.Lock()
					h.journal.Beat = now.UnixMilli()
					h.mu.Unlock()
				}
				check("beat", "外部心跳发送失败", !ok)
			}
			if count%15 == 0 || report {
				h.persist()
			}
			if report {
				reportText := fmt.Sprintf("线路 %d 条 · NKN %s · DHT 直连 %d · %s", sample.Lines, sample.NKN, sample.Peers, opt.local(now).Format("2006-01-02"))
				h.event("info", "每日运行报告 · "+reportText)
				alerts = append(alerts, reportText)
			}
			h.enqueueNotice(opt, alerts, now)
			api.flushNotices(ctx, opt, now)
			count++
		} else {
			h.mu.Lock()
			h.failures = map[string]int{}
			h.mu.Unlock()
			previous = nil
		}
		if opt.Backup && now.Sub(lastTry) > time.Hour {
			h.mu.Lock()
			run := !h.busy && now.Sub(time.UnixMilli(h.journal.LastBackup)) >= 24*time.Hour
			if run {
				h.busy = true
			}
			h.mu.Unlock()
			if run {
				lastTry = now
				_ = api.hubBackup(ctx)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
func containsHub(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
func (api *API) hubSample(ctx context.Context) (hubSample, []store.LineSummary) {
	limit, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	s := hubSample{At: time.Now().UnixMilli(), NKN: "unavailable", DHT: "disabled", Bluetooth: "unavailable", Signals: map[string]uint32{}}
	var lines []store.LineSummary
	if api.communications != nil {
		if t, e := api.communications.Status(limit); e == nil {
			s.Agent = t.Connected
			lines = t.Lines
		}
	}
	// SystemMetrics belongs to the cellular module. Host health must
	// remain available even when there is no module or ADB connection.
	s.Temp, s.RAM, s.Disk = hubHostMetrics(api.hub.dir)
	if api.nknNetwork != nil {
		s.NKN = api.nknNetwork.status().Runtime.State
	}
	if cfg, e := api.loadDHTSettings(); e == nil && cfg.Enabled {
		d := api.dhtRuntimeStatus(limit, cfg, false)
		s.DHT = d.State
		s.Peers = d.ConnectedPeers
	}
	if b := api.rustSimHubBluetooth; b != nil {
		s.Bluetooth = "已关闭"
		if !b.disabled.Load() {
			s.Bluetooth = "绑定信息不可用"
			if binds, e := rustsimbt.LoadPeerConfigs(b.profiles); e == nil {
				s.Bluetooth = fmt.Sprintf("已启用 · 绑定 %d 台", len(binds))
			}
		}
	}
	for i, l := range lines {
		if l.Signal != nil {
			s.Signals[fmt.Sprintf("线路 %d", i+1)] = *l.Signal
		}
	}
	s.Lines = len(lines)
	return s, lines
}

// Only a persistent failure on an explicitly enabled radio can trigger recovery.
// Never toggle USB, change SIM settings or start over during a call.
func (api *API) hubRepair(ctx context.Context, l store.LineSummary, limit int) {
	if api.communications == nil || api.deviceConfigurations == nil || !l.RadioDesiredEnabledKnown || !l.RadioDesiredEnabled {
		return
	}
	if !api.updateBusy.TryLock() {
		return
	}
	defer api.updateBusy.Unlock()
	if f := api.rollout.Load(); api.nativePending() || f != nil && f.snapshot().active() {
		return
	}
	if api.automaticWorkHold(time.Now()) != "" {
		return
	}
	h := &api.hub
	h.mu.Lock()
	now := time.Now()
	var recent []int64
	for _, t := range h.journal.Repairs {
		if now.Sub(time.UnixMilli(t)) < 24*time.Hour {
			recent = append(recent, t)
		}
	}
	if len(recent) >= limit || len(recent) > 0 && now.Sub(time.UnixMilli(recent[len(recent)-1])) < time.Hour {
		h.mu.Unlock()
		return
	}
	h.mu.Unlock()
	c, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	cfg, e := api.deviceConfigurations.DeviceConfiguration(c, l.ID)
	if e != nil || cfg.Revision == "" || cfg.FlightMode {
		return
	}
	if calls, err := api.communications.ActiveCalls(c); err != nil || len(calls) > 0 {
		return
	}
	if api.hub.config().Repair != limit || api.automaticWorkHold(time.Now()) != "" {
		return
	}
	h.mu.Lock()
	h.journal.Repairs = append(recent, now.UnixMilli())
	h.mu.Unlock()
	h.persist()
	_, err := api.deviceConfigurations.ApplyDeviceConfiguration(c, l.ID, agentclient.ApplyDeviceConfigurationRequest{RequestID: uuid.NewString(), ExpectedRevision: cfg.Revision, Operation: agentclient.DeviceConfigurationRestartModem})
	if err != nil {
		h.event("warning", "故障恢复请求失败或被设备拒绝")
	} else {
		h.event("info", "已请求重启故障模组，等待下次采样确认")
	}
}

// A fault on one SIM must not suppress an alert or recovery on another.
// Missing readings never establish recovery after the link disappears.
func checkStickIncidents(nodes []rustsimbt.DeviceView, check func(string, string, bool)) {
	for i, d := range nodes {
		if d.ID == "" {
			continue
		}
		v := d.Diagnostics
		if v.Availability.State == "updating" || v.Availability.State == "retrying" || v.Availability.State == "waiting" {
			continue
		}
		for _, item := range []struct{ code, label string }{
			{"line_pending", "SIM 节点管理在线，业务采样持续中断"}, {"modem_reset", "调制解调器近期出现复位"},
			{"ims_pending", "IMS 语音注册持续未确认"},
			{"offline", "SIM 节点离线"}, {"network", "SIM 节点未驻网"},

			{"space", "SIM 节点应用空间不足"}, {"data", "SIM 节点数据空间不足"},
			{"hot", "SIM 节点温度偏高"}, {"sms", "SIM 节点短信同步异常"},
			{"storage_error", "SIM 节点存储写入异常"},
			{"boot_fault", "SIM 节点启动异常"}, {"disk_risk", "SIM 节点存储健康异常"},
			{"disk_warning", "SIM 节点存储预警"}, {"slow_stop", "SIM 节点上次关机缓慢或未完成"},
			{"recovery_paused", "SIM 节点自动恢复已退避"}, {"stale_link", "SIM 节点状态已过期"},
		} {
			present := slices.Contains(v.Alerts, item.code)
			if !present {
				if item.code == "offline" && v.Layers.Management != "online" {
					continue
				}
				if item.code != "offline" && item.code != "line_pending" && item.code != "stale_link" && v.Availability.State != "online" {
					continue
				}
				switch item.code {
				case "ims_pending":
					if v.Layers.IMS != "volte" && v.Layers.IMS != "vowifi" {
						continue
					}
				case "hot":
					if d.Resources.Temperature == nil {
						continue
					}
				case "modem_reset":
					if v.SystemHealth == nil || v.SystemHealth.Radio == nil || v.SystemHealth.Radio.Resets == nil {
						continue
					}
				case "disk_risk", "disk_warning", "slow_stop", "recovery_paused", "boot_fault":
					if v.SystemHealth == nil {
						continue
					}
				case "space":
					if d.Resources.AppFree == nil {
						continue
					}
				case "data":
					if d.Resources.DataFree == nil {
						continue
					}
				case "sms":
					if !d.Registered || !d.Policy.Sync {
						continue
					}
				}
			}
			check("rustsimhub:"+shortIdentity(d.ID)+":"+item.code, fmt.Sprintf("节点 %d · %s", i+1, item.label), present)
		}
	}
}
