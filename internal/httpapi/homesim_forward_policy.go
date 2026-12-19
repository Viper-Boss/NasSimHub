package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/human-agent65535/modemdeck/internal/messageevents"
	"github.com/human-agent65535/modemdeck/internal/smsclass"
)

// A channel is a destination; rules are ordered and exclusive. The legacy
// fan-out is retained only as an explicit unmatched-message policy.
type forwardRule struct {
	Name     string            `json:"name"`
	Enabled  bool              `json:"enabled"`
	LineID   string            `json:"line_id"`
	Sender   string            `json:"sender"`
	Keyword  string            `json:"keyword"`
	Category smsclass.Category `json:"category"`
	Action   string            `json:"action"`
	Target   string            `json:"target"`
	Backup   string            `json:"backup"`
	Priority bool              `json:"priority"`
}
type forwardPolicy struct {
	Revision   int64         `json:"revision"`
	Unmatched  string        `json:"unmatched"`
	TTLMinutes int           `json:"ttl_minutes"`
	Rules      []forwardRule `json:"rules"`
}
type forwardPlan struct {
	Rule       int               `json:"rule"` // 1-based, 0 means unmatched
	Category   smsclass.Category `json:"category"`
	Action     string            `json:"action"`
	Targets    []string          `json:"targets"`
	Backup     string            `json:"backup"`
	Priority   bool              `json:"priority"`
	TTLMinutes int               `json:"ttl_minutes"`
}

func forwardChannel(settings homeSIMForwarderSettings, id string) (homeSIMForwarder, bool) {
	for _, ch := range settings.Forwarders {
		if ch.ID == id && ch.Enabled && forwarderSubscribesSMS(ch) {
			return ch, true
		}
	}
	return homeSIMForwarder{}, false
}

func (p forwardPolicy) valid(settings homeSIMForwarderSettings) bool {
	if p.Revision < 1 || (p.Unmatched != "all" && p.Unmatched != "drop") || p.TTLMinutes < 5 || p.TTLMinutes > 1440 || len(p.Rules) > 32 || p.Rules == nil {
		return false
	}
	for _, r := range p.Rules {
		if strings.TrimSpace(r.Name) == "" || len(r.Name) > 96 || len(r.LineID) > 128 || len(r.Sender) > 128 || len(r.Keyword) > 256 {
			return false
		}
		switch r.Category {
		case "", smsclass.CategoryOTP, smsclass.CategoryPromo, smsclass.CategoryNormal, smsclass.CategoryService, smsclass.CategoryUrgent:
		default:
			return false
		}
		switch r.Action {
		case "drop":
			if r.Target != "" || r.Backup != "" {
				return false
			}
		case "full", "masked", "notice":
			if r.Target == "" || r.Target == r.Backup || len(r.Target) > 64 || len(r.Backup) > 64 {
				return false
			}
			if r.Enabled {
				if _, ok := forwardChannel(settings, r.Target); !ok {
					return false
				}
				if _, ok := forwardChannel(settings, r.Backup); r.Backup != "" && !ok {
					return false
				}
			}
		default:
			return false
		}
	}
	return true
}

func (p forwardPolicy) route(settings homeSIMForwarderSettings, m messageevents.IncomingSMS) forwardPlan {
	plan := forwardPlan{Action: "drop", Targets: []string{}, Category: smsclass.Classify(m.Content), TTLMinutes: p.TTLMinutes}
	if plan.Category == smsclass.CategoryOTP {
		plan.TTLMinutes = 5
	}
	body := strings.ToLower(m.Content)
	for i, r := range p.Rules {
		if !r.Enabled || (r.LineID != "" && m.LineID != r.LineID) || (r.Sender != "" && !strings.EqualFold(strings.TrimSpace(r.Sender), strings.TrimSpace(m.Peer))) ||
			(r.Category != "" && plan.Category != r.Category) || !strings.Contains(body, strings.ToLower(strings.TrimSpace(r.Keyword))) {
			continue
		}
		plan.Rule = i + 1
		if r.Action == "drop" {
			return plan
		}
		plan.Action = r.Action
		plan.Priority = r.Priority
		if _, ok := forwardChannel(settings, r.Target); ok {
			plan.Targets = append(plan.Targets, r.Target)
			if _, ok := forwardChannel(settings, r.Backup); ok {
				plan.Backup = r.Backup
			}
		} else if _, ok := forwardChannel(settings, r.Backup); ok {
			plan.Targets = append(plan.Targets, r.Backup)
		}
		// Never reveal a message via the default rule after a destination disappeared.
		if len(plan.Targets) == 0 {
			plan.Action = "unavailable"
		}
		return plan
	}
	if p.Unmatched == "all" {
		plan.Action = "full"
		for _, ch := range settings.Forwarders {
			if ch.Enabled && forwarderSubscribesSMS(ch) {
				plan.Targets = append(plan.Targets, ch.ID)
			}
		}
	}
	return plan
}

func forwardClip(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	if limit < 3 {
		return ""
	}
	i := limit - 3
	for i > 0 && !utf8.RuneStart(text[i]) {
		i--
	}
	return text[:i] + "…"
}

func forwardContent(plan forwardPlan, m messageevents.IncomingSMS) (string, string) {
	body := strings.TrimSpace(m.Content)
	switch plan.Action {
	case "full":
		return "短信来自 " + forwardClip(m.Peer, 128), forwardClip(body, 1800)
	case "masked":
		// Preserve readable Chinese context but neither sender, numbers nor
		// non-Han letters. A notification-only rule reveals no body at all.
		body = strings.Map(func(r rune) rune {
			if unicode.IsNumber(r) || (unicode.IsLetter(r) && !unicode.Is(unicode.Han, r)) {
				return '•'
			}
			return r
		}, body)
		return "新短信（已脱敏）", forwardClip(body, 1800)
	default:
		return "新短信", "请在 NasSimHub 查看。"
	}
}

type forwardEnvelope struct {
	Nonce []byte `json:"nonce"`
	Data  []byte `json:"data"`
}

const forwardPolicyFile = "forwarder-policy-v2"
const forwardJournalFile = "forwarder-queue-v2"

// Seal both matching keywords and transient message payloads. Missing state
// uses defaults, but unreadable state must never silently fall back to fan-out.
func (api *API) readForwardFile(name string, out any) error {
	dir, ok := api.homeSIMDataDirectory()
	if !ok {
		return errors.New("no gateway data directory")
	}
	data, err := os.ReadFile(filepath.Join(dir, name+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if api.settingsSecrets == nil {
		return errors.New("missing gateway key")
	}
	var box forwardEnvelope
	if err = json.Unmarshal(data, &box); err != nil {
		return err
	}
	plain, err := api.settingsSecrets.Open(box.Nonce, box.Data, []byte(name))
	if err != nil {
		return err
	}
	return json.Unmarshal(plain, out)
}

func (api *API) writeForwardFile(name string, value any) error {
	dir, ok := api.homeSIMDataDirectory()
	if !ok || api.settingsSecrets == nil {
		return errors.New("secure storage unavailable")
	}
	plain, err := json.Marshal(value)
	if err != nil {
		return err
	}
	nonce, data, err := api.settingsSecrets.Seal(plain, []byte(name))
	if err != nil {
		return err
	}
	return writeHomeSIMJSON(filepath.Join(dir, name+".json"), forwardEnvelope{nonce, data})
}

func (api *API) readForwardPolicy() (forwardPolicy, error) {
	p := forwardPolicy{Revision: 1, Unmatched: "all", TTLMinutes: 120, Rules: []forwardRule{}}
	err := api.readForwardFile(forwardPolicyFile, &p)
	return p, err
}

func forwardUnavailable(w http.ResponseWriter) {
	writeError(w, 503, "forward_storage", "Encrypted forwarding storage unavailable", "")
}
func (api *API) homeSIMForwarderPolicy(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != "GET" && r.Method != "PUT" {
		w.Header().Set("Allow", "GET, PUT")
		writeError(w, 405, "method_not_allowed", "Use GET or PUT", "")
		return
	}
	var next forwardPolicy
	if r.Method == "PUT" && !decodeJSONBody(w, r, &next) {
		return
	}
	api.homeSIMForwarderMu.Lock()
	defer api.homeSIMForwarderMu.Unlock()
	p, err := api.readForwardPolicy()
	if err != nil {
		forwardUnavailable(w)
		return
	}
	if r.Method == "PUT" {
		if next.Revision != p.Revision {
			writeError(w, 409, "revision_conflict", "Reload rules before saving", "revision")
			return
		}
		if !next.valid(api.loadHomeSIMForwarderSettings()) {
			writeError(w, 400, "invalid_argument", "Check forwarding rules and enabled channels", "rules")
			return
		}
		next.Revision++
		if api.writeForwardFile(forwardPolicyFile, next) != nil {
			forwardUnavailable(w)
			return
		}
		p = next
	}
	writeJSON(w, 200, p)
}

// Evaluate a draft using the exact production classifier without publishing,
// retaining, logging or returning the supplied example content.
func (api *API) homeSIMForwarderSimulate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req struct {
		Policy  forwardPolicy `json:"policy"`
		LineID  string        `json:"line_id"`
		Sender  string        `json:"sender"`
		Content string        `json:"content"`
	}
	if !decodeJSONBody(w, r, &req) {
		return
	}
	channels := api.loadHomeSIMForwarderSettings()
	if !req.Policy.valid(channels) || len(req.Sender) > 128 || len(req.LineID) > 128 || len(req.Content) > 8192 {
		writeError(w, 400, "invalid_argument", "Invalid sample or rule", "rules")
		return
	}
	writeJSON(w, 200, req.Policy.route(channels, messageevents.IncomingSMS{LineID: req.LineID, Peer: req.Sender, Content: req.Content}))
}
