package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/human-agent65535/modemdeck/internal/messageevents"
	"github.com/human-agent65535/modemdeck/internal/smsclass"
)

const forwardMaxActive = 256
const forwardHistoryLimit = 160
const forwardSeenLimit = 1024

// All fields protected by homeSIMForwarderMu. Network I/O never holds it.
type forwardRuntime struct {
	journal *forwardJournal
	dirty   bool
	wake    chan struct{}
}
type forwardJournal struct {
	Jobs      []forwardJob
	Seen      []string
	Overflows int
}
type forwardReceipt struct {
	ID            string            `json:"id"`
	Created       int64             `json:"created"`
	Expires       int64             `json:"expires"`
	Next          int64             `json:"next"`
	Category      smsclass.Category `json:"category"`
	Action        string            `json:"action"`
	Target        string            `json:"target"`
	FailedPrimary string            `json:"failed_primary,omitempty"`
	Priority      bool              `json:"priority"`
	BackupUsed    bool              `json:"backup_used"`
	State         string            `json:"state"`
	Reason        string            `json:"reason"`
	Attempts      int               `json:"attempts"`
}
type forwardJob struct {
	MatchedAt     int64
	Rule          int
	Trace         []attemptTrace
	Duplicates    int
	LastDuplicate int64
	forwardReceipt
	SourceSMS                       int64
	SourceLine                      string
	Title, Body                     string
	Backup                          string
	ChannelRevision, PolicyRevision int64
	Round                           int
}

func (j *forwardJob) finish(state, reason string) {
	j.State = state
	j.Reason = reason
	j.Next = 0
	if state != "failed" && state != "unknown" {
		j.Title = ""
		j.Body = ""
	}
}

func (j *forwardJob) retryable(now int64) bool {
	return (j.State == "unknown" || j.State == "failed") && j.Title != "" && now < j.Expires
}

func (j *forwardJob) pending() bool {
	return j.State == "queued" || j.State == "retry"
}

func (q *forwardJournal) prune(now int64) bool {
	changed := false
	history := 0
	kept := q.Jobs[:0]
	for _, job := range q.Jobs {
		if job.Expires <= now && job.pending() {
			job.finish("expired", "ttl")
			changed = true
		}
		if job.Expires <= now && (job.State == "failed" || job.State == "unknown") && job.Title != "" {
			// Drop content, but keep the observed outcome so expired failures do
			// not make the channel health statistics look better over time.
			job.Title, job.Body = "", ""
			changed = true
		}
		if !job.pending() && job.State != "sending" {
			history++
			if history > forwardHistoryLimit {
				changed = true
				continue
			}
		}
		kept = append(kept, job)
	}
	if changed {
		clear(q.Jobs[len(kept):])
		q.Jobs = kept
	}
	return changed
}

// Nothing is sent until the claim has been durably recorded. A restart while
// sending means that delivery is ambiguous. Automatic replay could duplicate it.
func (api *API) journalLocked() (*forwardJournal, error) {
	rt := &api.forwardRuntime
	if rt.journal == nil {
		var q forwardJournal
		if err := api.readForwardFile(forwardJournalFile, &q); err != nil {
			return nil, err
		}
		for i := range q.Jobs {
			if q.Jobs[i].State == "sending" {
				q.Jobs[i].finish("unknown", "interrupted")
				q.Jobs[i].traceResult()
				rt.dirty = true
			}
		}
		rt.journal = &q
	}
	if rt.journal.prune(time.Now().Unix()) {
		rt.dirty = true
	}
	if rt.dirty {
		if err := api.saveJournalLocked(); err != nil {
			return nil, err
		}
	}
	return rt.journal, nil
}

func (api *API) saveJournalLocked() error {
	rt := &api.forwardRuntime
	// Preserve live delivery on old installations with no secret box. Never
	// persist an unencrypted message, even temporarily.
	if api.settingsSecrets != nil {
		if err := api.writeForwardFile(forwardJournalFile, rt.journal); err != nil {
			rt.dirty = true
			return err
		}
	}
	rt.dirty = false
	return nil
}
func (api *API) wakeForwarderLocked() {
	select {
	case api.forwardRuntime.wake <- struct{}{}:
	default:
	}
}

func forwardEventKey(m messageevents.IncomingSMS) string {
	key := m.MessageID
	if key == "" {
		key = m.Timestamp + "\x00" + m.Peer + "\x00" + m.Content
	}
	digest := sha256.Sum256([]byte(m.LineID + "\x00" + key))
	return hex.EncodeToString(digest[:16])
}

func (api *API) queueForwardEvent(m messageevents.IncomingSMS) error {
	api.homeSIMForwarderMu.Lock()
	defer api.homeSIMForwarderMu.Unlock()
	settings := api.loadHomeSIMForwarderSettings()
	if len(settings.Forwarders) == 0 {
		api.noForwardChannel(m)
		return nil
	}
	p, err := api.readForwardPolicy()
	if err != nil {
		return err
	}
	plan := p.route(settings, m)
	paused := api.pausedForLine(m.LineID, false, time.Now())
	if paused {
		plan.Action = "drop"
		plan.Targets = nil
		plan.Backup = ""
	}
	if plan.Rule == 0 && plan.Action == "full" && len(plan.Targets) == 0 {
		api.noForwardChannel(m)
		return nil
	}
	q, err := api.journalLocked()
	if err != nil {
		return err
	}
	key := forwardEventKey(m)
	for _, seen := range q.Seen {
		if seen == key {
			for i := range q.Jobs {
				j := &q.Jobs[i]
				if strings.HasPrefix(j.ID, key+"-") {
					j.Duplicates++
					j.LastDuplicate = time.Now().UnixMilli()
				}
			}
			return api.saveJournalLocked()
		}
	}
	q.Seen = append(q.Seen, key)
	if len(q.Seen) > forwardSeenLimit {
		q.Seen = q.Seen[len(q.Seen)-forwardSeenLimit:]
	}
	now := time.Now().UTC()
	created := now.Unix()
	if !m.ObservedAt.IsZero() && m.ObservedAt.Before(now) {
		created = m.ObservedAt.Unix()
	}
	// Respect the message's original age after a disconnected modem catches up.
	if sent, err := time.Parse(time.RFC3339, m.Timestamp); err == nil && sent.Unix() < created {
		created = sent.Unix()
	}
	expires := created + int64(plan.TTLMinutes)*60
	active := 0
	for i := range q.Jobs {
		if q.Jobs[i].pending() || q.Jobs[i].State == "sending" {
			active++
		}
	}
	targets := plan.Targets
	if len(targets) == 0 {
		targets = []string{""}
	}
	jobs := make([]forwardJob, 0, len(targets))
	for idx, target := range targets {
		source, _ := strconv.ParseInt(m.MessageID, 10, 64)
		j := forwardJob{
			SourceSMS: source, SourceLine: m.LineID, MatchedAt: now.UnixMilli(), Rule: plan.Rule,
			forwardReceipt: forwardReceipt{ID: key + "-" + strconv.Itoa(idx), Created: created, Expires: expires, Category: plan.Category,
				Action: plan.Action, Target: target, Priority: plan.Priority, State: "queued", Next: now.Unix()},
			ChannelRevision: settings.Revision, PolicyRevision: p.Revision, Backup: plan.Backup,
		}
		switch {
		case paused:
			j.finish("dropped", "paused")
		case plan.Action == "drop":
			j.finish("dropped", "rule")
		case target == "":
			j.finish("cancelled", "unavailable")
		case expires <= now.Unix():
			j.finish("expired", "ttl")
		case active >= forwardMaxActive:
			q.Overflows++
			j.finish("cancelled", "capacity")
		default:
			j.Title, j.Body = forwardContent(plan, m)
			active++
		}
		jobs = append(jobs, j)
	}
	q.Jobs = append(jobs, q.Jobs...)
	q.prune(now.Unix())
	err = api.saveJournalLocked()
	if err == nil {
		api.wakeForwarderLocked()
	}
	return err
}

func (api *API) forwardTargetLocked(j *forwardJob) (homeSIMForwarder, bool) {
	settings := api.loadHomeSIMForwarderSettings()
	p, err := api.readForwardPolicy()
	if err != nil || j.ChannelRevision != settings.Revision || j.PolicyRevision != p.Revision {
		return homeSIMForwarder{}, false
	}
	return forwardChannel(settings, j.Target)
}

func (api *API) claimForward() (forwardJob, homeSIMForwarder, bool) {
	api.homeSIMForwarderMu.Lock()
	defer api.homeSIMForwarderMu.Unlock()
	q, err := api.journalLocked()
	if err != nil {
		return forwardJob{}, homeSIMForwarder{}, false
	}
	now := time.Now().Unix()
	for {
		var selected *forwardJob
		for i := len(q.Jobs) - 1; i >= 0; i-- {
			job := &q.Jobs[i]
			if job.pending() && job.Next <= now && (selected == nil || (job.Priority && !selected.Priority)) {
				selected = job
			}
		}
		if selected == nil {
			return forwardJob{}, homeSIMForwarder{}, false
		}
		target, ok := api.forwardTargetLocked(selected)
		if !ok {
			selected.finish("cancelled", "changed")
			if api.saveJournalLocked() != nil {
				return forwardJob{}, homeSIMForwarder{}, false
			}
			continue
		}
		before := *selected
		selected.State = "sending"
		selected.Attempts++
		selected.traceClaim(target.Type)
		selected.Round++
		selected.Next = 0
		if api.saveJournalLocked() != nil {
			*selected = before
			return forwardJob{}, homeSIMForwarder{}, false
		}
		return *selected, target, true
	}
}

func (j *forwardJob) complete(err error, now int64) {
	defer j.traceResult()
	if err == nil {
		j.finish("sent", "")
		return
	}
	if now >= j.Expires {
		j.finish("expired", "ttl")
		return
	}
	var failure *forwardFailure
	if !errors.As(err, &failure) {
		j.finish("unknown", "unconfirmed")
		return
	}
	if failure.retry && j.Round > 0 && j.Round <= 3 {
		next := now + []int64{10, 60, 300}[j.Round-1]
		if next < j.Expires {
			j.State = "retry"
			j.Reason = failure.reason
			j.Next = next
			return
		}
	}
	if j.Backup != "" {
		j.State = "queued"
		j.FailedPrimary = j.Target
		j.Target = j.Backup
		j.Backup = ""
		j.BackupUsed = true
		j.Round = 0
		j.Next = now
		j.Reason = failure.reason
		return
	}
	j.finish("failed", failure.reason)
}

func (api *API) finishForward(id string, sendErr error) {
	api.homeSIMForwarderMu.Lock()
	defer api.homeSIMForwarderMu.Unlock()
	for i := range api.forwardRuntime.journal.Jobs {
		job := &api.forwardRuntime.journal.Jobs[i]
		if job.ID == id && job.State == "sending" {
			job.complete(sendErr, time.Now().Unix())
			if job.State == "sent" && job.SourceSMS > 0 && api.rustTransport != nil {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				err := api.rustTransport.ConfirmSMS(ctx, job.SourceSMS, job.SourceLine)
				cancel()
				if err != nil && api.logger != nil {
					api.logger.Warn("paired SMS read receipt unavailable")
				}
			}
			if err := api.saveJournalLocked(); err != nil && api.logger != nil {
				api.logger.Warn("SMS forwarding receipt unavailable")
			}
			if sendErr != nil && api.logger != nil {
				api.logger.Warn("SMS forward failed", "reason", job.Reason)
			}
			return
		}
	}
}

func (api *API) drainForwards(ctx context.Context) {
	for ctx.Err() == nil {
		j, ch, ok := api.claimForward()
		if !ok {
			return
		}
		timeout := forwarderRequestTimeout
		if ch.Type == "nkn" {
			timeout = nknTestTimeout
		}
		if left := time.Until(time.Unix(j.Expires, 0)); left < timeout {
			timeout = left
		}
		sendCtx, stop := context.WithTimeout(ctx, timeout)
		sendCtx = context.WithValue(sendCtx, forwardExpiryKey{}, j.Expires)
		sendCtx = context.WithValue(sendCtx, forwardDeliveryKey{}, j.ID)
		err := api.deliverForwarderMessage(sendCtx, ch, j.Title, j.Body)
		stop()
		api.finishForward(j.ID, err)
	}
}

type forwardExpiryKey struct{}

// Subscription and delivery are separate so a slow remote service cannot
// block the shared SMS event feed or grow an unbounded goroutine pool.
func (api *API) StartHomeSIMForwarderWorker(ctx context.Context) {
	if api.messageEvents == nil {
		return
	}
	api.homeSIMForwarderMu.Lock()
	if api.forwardRuntime.wake != nil {
		api.homeSIMForwarderMu.Unlock()
		return
	}
	wake := make(chan struct{}, 1)
	api.forwardRuntime.wake = wake
	api.homeSIMForwarderMu.Unlock()
	updates, cancel := api.messageEvents.Subscribe()
	go func() {
		defer func() { cancel() }()
		for {
			select {
			case <-ctx.Done():
				return
			case m, ok := <-updates:
				if !ok {
					cancel()
					select {
					case <-ctx.Done():
						return
					case <-time.After(time.Second):
					}
					updates, cancel = api.messageEvents.Subscribe()
					continue
				}
				if err := api.queueForwardEvent(m); err != nil && api.logger != nil {
					api.logger.Warn("SMS queue storage unavailable")
				}
			}
		}
	}()
	go func() {
		timer := time.NewTicker(5 * time.Second)
		defer timer.Stop()
		defer func() { api.homeSIMForwarderMu.Lock(); api.forwardRuntime.wake = nil; api.homeSIMForwarderMu.Unlock() }()
		for {
			api.drainForwards(ctx)
			select {
			case <-ctx.Done():
				return
			case <-wake:
			case <-timer.C:
			}
		}
	}()
}

func (api *API) homeSIMForwarderHistory(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req struct {
		ID       string `json:"id"`
		Attempts int    `json:"attempts"`
	}
	if r.Method != "GET" && r.Method != "POST" {
		w.Header().Set("Allow", "GET, POST")
		writeError(w, 405, "method_not_allowed", "Use GET or POST", "")
		return
	}
	if r.Method == "POST" && !decodeJSONBody(w, r, &req) {
		return
	}
	api.homeSIMForwarderMu.Lock()
	defer api.homeSIMForwarderMu.Unlock()
	q, err := api.journalLocked()
	if err != nil {
		forwardUnavailable(w)
		return
	}
	now := time.Now().Unix()
	if r.Method == "POST" {
		if api.forwardRuntime.wake == nil {
			forwardUnavailable(w)
			return
		}
		var found *forwardJob
		active := 0
		for i := range q.Jobs {
			j := &q.Jobs[i]
			if j.pending() || j.State == "sending" {
				active++
			}
			if j.ID == req.ID {
				found = j
			}
		}
		if found == nil || !found.retryable(now) || found.Attempts != req.Attempts || active >= forwardMaxActive {
			writeError(w, 409, "not_retryable", "Delivery cannot be retried", "id")
			return
		}
		if _, ok := api.forwardTargetLocked(found); !ok {
			writeError(w, 409, "channel_changed", "Configuration changed", "id")
			return
		}
		before := *found
		found.Round = 0
		found.State = "queued"
		found.Reason = "manual"
		found.Next = now
		if api.saveJournalLocked() != nil {
			*found = before
			forwardUnavailable(w)
			return
		}
		api.wakeForwarderLocked()
	}
	type receipt struct {
		forwardReceipt
		CanRetry bool `json:"can_retry"`
	}
	rows := make([]receipt, 0, len(q.Jobs))
	settings := api.loadHomeSIMForwarderSettings()
	p, policyErr := api.readForwardPolicy()
	for _, j := range q.Jobs {
		rows = append(rows, receipt{j.forwardReceipt, api.forwardRuntime.wake != nil && j.retryable(now) && policyErr == nil && p.Revision == j.PolicyRevision && settings.Revision == j.ChannelRevision})
	}
	body := map[string]any{"rows": rows, "durable": api.settingsSecrets != nil, "running": api.forwardRuntime.wake != nil, "overflows": q.Overflows}
	writeJSON(w, 200, body)
}
