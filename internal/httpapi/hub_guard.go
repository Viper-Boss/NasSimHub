package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/human-agent65535/modemdeck/internal/store"
)

type hubSIM struct {
	BlockRoamingSMS, BlockRoamingCalls                            bool
	Phone, Origin, Note, LastTopUp, BackupLine, PreferredPrefixes string
	RouteFrom, RouteTo                                            *int
	ID                                                            string
	ManualCalls, PauseForward                                     bool
	QuietStart, QuietEnd                                          *int
	Expires, LastUse                                              string
	IdleDays                                                      *int
	KeepDays                                                      *int
	Renewals                                                      []string
	Threshold                                                     *float64
	History                                                       []struct {
		At      string
		Balance *float64
	}
}

func (api *API) outboundCost(line string, sms bool) (bool, error) {
	api.hub.fs.Lock()
	defer api.hub.fs.Unlock()
	if _, ok := api.homeSIMDataDirectory(); !ok {
		return false, nil
	}
	data, err := api.hubRead("sim-assets")
	if err != nil || data.Revision == 0 {
		return false, err
	}
	var book struct{ Cards []hubSIM }
	if err = json.Unmarshal(data.Value, &book); err != nil {
		return false, err
	}
	for _, c := range book.Cards {
		if c.ID != "line:"+line {
			continue
		}
		if sms {
			return c.BlockRoamingSMS, nil
		}
		return c.BlockRoamingCalls, nil
	}
	return false, nil
}

func (c hubSIM) validRoute() bool {
	if len(c.Phone) > 26 || len(c.Note) > 1024 || len(c.Origin) > 384 || len(c.BackupLine) > 256 || len(c.PreferredPrefixes) > 512 ||
		(c.BackupLine != "" && "line:"+c.BackupLine == c.ID) {
		return false
	}
	if c.LastTopUp != "" {
		if _, err := time.Parse(time.DateOnly, c.LastTopUp); err != nil {
			return false
		}
	}
	if c.PreferredPrefixes != "" {
		for _, p := range strings.Split(strings.ReplaceAll(c.PreferredPrefixes, "，", ","), ",") {
			p = strings.TrimPrefix(strings.TrimSpace(p), "+")
			if len(p) < 1 || len(p) > 15 || strings.Trim(p, "0123456789") != "" {
				return false
			}
		}
	}
	return c.RouteFrom == nil && c.RouteTo == nil || c.RouteFrom != nil && c.RouteTo != nil && *c.RouteFrom >= 0 && *c.RouteFrom <= 23 && *c.RouteTo >= 0 && *c.RouteTo <= 23 && *c.RouteFrom != *c.RouteTo
}

func (c hubSIM) silent(now time.Time) bool {
	if c.QuietStart == nil || c.QuietEnd == nil {
		return false
	}
	a, b := *c.QuietStart, *c.QuietEnd
	if a < 0 || b < 0 || a > 23 || b > 23 || a == b {
		return false
	}
	hour := now.Hour()
	return (a < b && hour >= a && hour < b) || (a > b && (hour >= a || hour < b))
}
func (api *API) simCards() ([]hubSIM, error) {
	if !api.hub.initialized() {
		return nil, nil
	}
	d, e := api.hubRead("sim-assets")
	if e != nil || d.Revision == 0 {
		return nil, e
	}
	var book struct{ Cards []hubSIM }
	if e = json.Unmarshal(d.Value, &book); e != nil {
		return nil, e
	}
	return book.Cards, nil
}
func (h *hubRuntime) initialized() bool { h.mu.Lock(); defer h.mu.Unlock(); return h.ready }
func (api *API) pausedForLine(line string, call bool, now time.Time) bool {
	cards, e := api.simCards()
	if e != nil {
		return true
	}
	for _, card := range cards {
		if card.ID == "line:"+line {
			return (call && card.ManualCalls) || (!call && card.PauseForward) || card.silent(api.hub.config().local(now))
		}
	}
	return false
}

type hubNotice struct {
	Text     string `json:"text"`
	Created  int64  `json:"created"`
	Next     int64  `json:"next"`
	Failures int    `json:"failures"`
	Target   string `json:"target"`
}

func (h *hubRuntime) enqueueNotice(opt hubOptions, alerts []string, now time.Time) {
	if opt.Channel == "" || len(alerts) == 0 {
		return
	}
	h.mu.Lock()
	q := h.journal.Pending
	if len(q) >= 32 {
		q = q[len(q)-31:]
	}
	h.journal.Pending = append(q, hubNotice{Created: now.Unix(), Text: strings.Join(alerts, "\n"), Target: opt.Channel})
	h.mu.Unlock()
	h.persist()
}

// Only operational messages enter this outbox. A changed recipient never inherits older events.
func (api *API) flushNotices(ctx context.Context, opt hubOptions, now time.Time) {
	h := &api.hub
	h.mu.Lock()
	var send []string
	pending := h.journal.Pending
	old := len(pending)
	for len(pending) > 0 && (pending[0].Target != opt.Channel || now.Unix()-pending[0].Created > 86400) {
		pending = pending[1:]
	}
	h.journal.Pending = pending
	if len(pending) > 0 && !opt.quiet(now) && pending[0].Next <= now.Unix() {
		for _, p := range pending {
			if len(send) >= 6 || p.Target != opt.Channel {
				break
			}
			send = append(send, opt.local(time.Unix(p.Created, 0)).Format("15:04")+"  "+p.Text)
		}
	}
	h.mu.Unlock()
	if len(send) == 0 {
		if old != len(pending) {
			h.persist()
		}
		return
	}
	delivered := false
	for _, id := range []string{opt.Channel, opt.Fallback} {
		if id == "" || ctx.Err() != nil {
			continue
		}
		ch := api.hubChannel(id)
		if ch == nil {
			continue
		}
		limit, cancel := context.WithTimeout(ctx, 15*time.Second)
		e := api.deliverForwarderMessage(limit, *ch, "NasSimHub 运行通知", strings.Join(send, "\n"))
		cancel()
		if e == nil {
			delivered = true
			break
		}
	}
	h.mu.Lock()
	if delivered {
		h.journal.Pending = pending[len(send):]
	} else {
		pending[0].Failures++
		pending[0].Next = now.Unix() + []int64{60, 300, 900, 3600}[min(3, pending[0].Failures-1)]
	}
	firstFailure := !delivered && pending[0].Failures == 1
	h.mu.Unlock()
	if firstFailure {
		h.event("warning", "运维通知投递失败，已安排重试")
	} else {
		h.persist()
	}
}

func shortIdentity(s string) string {
	b := sha256.Sum256([]byte(s))
	return hex.EncodeToString(b[:12])
}
func (h *hubRuntime) observeSIM(lines []store.LineSummary) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.journal.Identities == nil {
		h.journal.Identities = map[string]string{}
	}
	var changes []string
	counts := map[string]int{}
	for _, l := range lines {
		counts[l.DeviceIMEI]++
	}
	for i, l := range lines {
		if l.DeviceIMEI == "" || l.ICCID == "" || counts[l.DeviceIMEI] != 1 {
			continue
		}
		device := shortIdentity("slot:" + l.DeviceIMEI)
		card := shortIdentity("sim:" + l.ICCID)
		if previous := h.journal.Identities[device]; previous != "" && previous != card {
			changes = append(changes, fmt.Sprintf("线路 %d 检测到 SIM 卡变更，请核对套餐和自动化规则", i+1))
		}
		if len(h.journal.Identities) < 128 || h.journal.Identities[device] != "" {
			h.journal.Identities[device] = card
		}
	}
	return changes
}

var hubBalance = regexp.MustCompile(`(?:账户余额|帐户余额|话费余额|可用余额|当前余额|剩余话费|话费剩余|余额)(?:约为|为|是|还有|仅剩)?[：:¥￥]*(-?[0-9]{1,7}(?:[.][0-9]{1,4})?)元`)
var hubProvider = regexp.MustCompile(`^(?:[+]86|0086|86)?(?:10086|1008611|10010|10011|10000|10001|10099)$`)

func carrierBalance(m store.Message) (float64, bool) {
	if m.Direction != "incoming" || !hubProvider.MatchString(m.Peer) || strings.Contains(m.Content, "验证码") || strings.Contains(m.Content, "退订") {
		return 0, false
	}
	found := hubBalance.FindStringSubmatch(strings.Join(strings.Fields(m.Content), ""))
	if len(found) != 2 {
		return 0, false
	}
	v, err := strconv.ParseFloat(found[1], 64)
	return v, err == nil
}

// Expiry reminders use calendar days in the selected time zone. Missing activity evidence is unknown.
func (api *API) checkSIMs(ctx context.Context, now time.Time, check func(string, string, bool)) {
	cards, e := api.simCards()
	check("sim-book", "SIM 档案读取失败", e != nil)
	if e != nil || len(cards) == 0 {
		return
	}
	today := now.Format("2006-01-02")
	due := now.AddDate(0, 0, 7).Format("2006-01-02")
	lastCalls := map[string]string{}
	if api.repository != nil {
		calls, err := api.repository.Calls(ctx, store.CallQuery{Kind: store.CallKindAll, Limit: 100})
		if err == nil {
			for _, c := range calls {
				if t, e := time.Parse(time.RFC3339, c.StartedAt); e == nil && !t.After(now) && !c.Missed && c.DurationSeconds > 0 {
					d := t.In(now.Location()).Format("2006-01-02")
					if lastCalls[c.LineID] < d {
						lastCalls[c.LineID] = d
					}
				}
			}
		}
	}
	for i, c := range cards {
		if ctx.Err() != nil {
			return
		}
		id := shortIdentity(c.ID)
		label := fmt.Sprintf("SIM 档案 %d", i+1)
		_, e := time.Parse("2006-01-02", c.Expires)
		check("due:"+id, label+" 套餐将于 7 天内到期或已过期", e == nil && c.Expires <= due)
		soon, expired := c.keepDue(now)
		check("keep:"+id, label+" 保号周期将在 7 天内到期，请核对运营商规则", soon)
		check("keep-late:"+id, label+" 已到自设保号日期，请核对并手动重计", expired)
		last := c.LastUse
		stamp := time.Time{}
		var balance *float64
		for _, v := range c.History {
			if t, e := time.Parse(time.RFC3339, v.At); e == nil && v.Balance != nil && t.After(stamp) {
				stamp = t
				balance = v.Balance
			}
		}
		if line, ok := strings.CutPrefix(c.ID, "line:"); ok && line != "" && api.repository != nil {
			if d := lastCalls[line]; last < d {
				last = d
			}
			messages, e := api.repository.Messages(ctx, store.MessageQuery{LineID: line, Limit: 100})
			if e != nil {
				continue
			}
			for _, m := range messages {
				t, e := time.Parse(time.RFC3339, m.Timestamp)
				if e != nil || m.LineID != line || t.After(now) {
					continue
				}
				if d := t.In(now.Location()).Format("2006-01-02"); last < d {
					last = d
				}
				if v, ok := carrierBalance(m); ok && t.After(stamp) {
					stamp = t
					balance = &v
				}
			}
		}
		check("low:"+id, label+" 可用话费低于或等于阈值", balance != nil && c.Threshold != nil && *balance <= *c.Threshold)
		_, err := time.Parse("2006-01-02", last)
		check("idle:"+id, label+" 长期无通信记录", err == nil && c.IdleDays != nil && *c.IdleDays > 0 && *c.IdleDays <= 36500 && last <= now.AddDate(0, 0, -*c.IdleDays).Format("2006-01-02") && last < today)
	}
}

// Report the most severe eMMC indicator the kernel exposes. A zero
// lifetime or an absent attribute means there is no supported reading.
func emmcWear(root string) string {
	paths, _ := filepath.Glob(filepath.Join(root, "mmcblk[0-9]*", "device"))
	grade := 0
	for _, dir := range paths {
		if _, e := strconv.ParseUint(strings.TrimPrefix(filepath.Base(filepath.Dir(dir)), "mmcblk"), 10, 32); e != nil {
			continue
		}
		life, _ := os.ReadFile(filepath.Join(dir, "life_time"))
		for _, s := range strings.Fields(string(life)) {
			v, e := strconv.ParseUint(s, 0, 8)
			if e != nil || v == 0 || v > 11 {
				continue
			}
			switch {
			case v == 11:
				grade = 3
			case v >= 9:
				grade = max(2, grade)
			default:
				grade = max(1, grade)
			}
		}
		eol, _ := os.ReadFile(filepath.Join(dir, "pre_eol_info"))
		if v, e := strconv.ParseUint(strings.TrimSpace(string(eol)), 0, 8); e == nil && v <= 3 {
			grade = max(grade, int(v))
		}
	}
	return [...]string{"unknown", "normal", "warn", "critical"}[grade]
}

type healthLine struct {
	Number     int     `json:"number"`
	State      string  `json:"state"`
	Registered *bool   `json:"registered"`
	SIM        *bool   `json:"sim"`
	Signal     *uint32 `json:"signal"`
	Voice      bool    `json:"voice"`
	SMS        bool    `json:"sms"`
	Media      bool    `json:"media"`
	LTE        *bool   `json:"lte"`
	Hint       string  `json:"hint"`
}

func (api *API) hubDiagnose(w http.ResponseWriter, r *http.Request, deep bool) {
	ctx, cancel := context.WithTimeout(r.Context(), 28*time.Second)
	defer cancel()
	s, lines := api.hubSample(ctx)
	list := []healthLine{}
	var wifi *bool
	var calls *int
	if api.communications != nil {
		if all, e := api.communications.ActiveCalls(ctx); e == nil {
			n := len(all)
			calls = &n
		}
	}
	for i, l := range lines {
		info := healthLine{Number: i + 1, State: l.State, Signal: l.Signal, Voice: l.Capabilities.Voice, SMS: l.Capabilities.Messaging, Media: l.Capabilities.Media}
		if l.RegistrationStateKnown {
			v := l.RegistrationStateCode == 1 || l.RegistrationStateCode == 5
			info.Registered = &v
		}
		if l.ICCID != "" || l.IMSI != "" {
			v := true
			info.SIM = &v
		}
		if deep && calls != nil && *calls == 0 && ctx.Err() == nil {
			sub, done := context.WithTimeout(ctx, 2500*time.Millisecond)
			if api.lineServices != nil {
				id := l.EndpointID
				if id == "" {
					id = l.ID
				}
				if sim, err := api.lineServices.SIMStatus(sub, id); err == nil {
					info.SIM = &sim.Present
				}
			}
			if api.deviceConfigurations != nil {
				if conf, e := api.deviceConfigurations.DeviceConfiguration(sub, l.ID); e == nil && conf.VoLTE.ModemCapabilityKnown {
					info.LTE = &conf.VoLTE.ModemCapabilityEnabled
				}
			}
			done()
		}
		switch {
		case info.SIM != nil && !*info.SIM:
			info.Hint = "检查插卡方向及卡槽"
		case l.RadioDesiredEnabledKnown && !l.RadioDesiredEnabled:
			info.Hint = "无线已手动关闭"
		case l.EmergencyOnly:
			info.Hint = "仅限紧急服务，请检查运营商与漫游权限"
		case l.RegistrationStateKnown && l.RegistrationStateCode == 3:
			info.Hint = "注册被拒绝，请核对卡状态和套餐"
		case l.RegistrationStateKnown && l.RegistrationStateCode == 2:
			info.Hint = "正在搜索网络"
		case l.State == "failed":
			info.Hint = "模组报错，请检查供电与 USB 连接"
		case info.Registered != nil && !*info.Registered:
			info.Hint = "尚未注册，请检查信号及运营商"
		case !info.Media:
			info.Hint = "未报告语音媒体能力"
		default:
			info.Hint = "未发现明确故障"
		}
		list = append(list, info)
	}
	if deep && calls != nil && *calls == 0 && api.deviceConfigurations != nil {
		if v, e := api.deviceConfigurations.VowifiDiagnostics(ctx); e == nil && v.BroadbandPath.Ike.Attempted {
			wifi = &v.BroadbandPath.Ike.Reachable
		}
	}
	api.hub.mu.Lock()
	pending := len(api.hub.journal.Pending)
	lastBackup := api.hub.journal.LastBackup
	api.hub.mu.Unlock()
	writeJSON(w, 200, map[string]any{"sample": s, "lines": list, "wifi": wifi, "calls": calls, "pending": pending, "deep": deep, "lastBackup": lastBackup, "wear": emmcWear("/sys/block")})
}
