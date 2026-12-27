package httpapi

import (
	"context"
	"net/http"
	"strconv"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/store"
)

type smsEvidenceReader interface {
	SMSEvidence(context.Context, string, string, int64) (store.SMSEvidence, bool, error)
}

type dispatchResult struct {
	Rule          int            `json:"rule"`
	MatchedAt     int64          `json:"matched_at,omitempty"`
	LastDuplicate int64          `json:"last_duplicate,omitempty"`
	Duplicates    int            `json:"duplicates,omitempty"`
	Reason        string         `json:"reason,omitempty"`
	Trace         []attemptTrace `json:"trace,omitempty"`
	State         string         `json:"state"`
	Attempts      int            `json:"attempts"`
	Backup        bool           `json:"backup"`
}

// Read only the live, initialized queue. journalLocked() can prune or
// persist changes, so it must not run as a side effect of reading a message.
func (api *API) smsDispatches(line string, id int64) *[]dispatchResult {
	if !api.homeSIMForwarderMu.TryLock() {
		return nil
	}
	defer api.homeSIMForwarderMu.Unlock()
	journal := api.forwardRuntime.journal
	if journal == nil {
		return nil
	}
	rows := []dispatchResult{}
	for _, j := range journal.Jobs {
		if j.SourceSMS != id || j.SourceLine != line {
			continue
		}
		switch j.State {
		case "sent", "unknown", "sending", "queued", "retry", "cancelled", "expired", "failed", "dropped":
			rows = append(rows, dispatchResult{State: j.State, Attempts: j.Attempts, Backup: j.BackupUsed, Rule: j.Rule, MatchedAt: j.MatchedAt, Duplicates: j.Duplicates, LastDuplicate: j.LastDuplicate, Reason: j.Reason, Trace: append([]attemptTrace(nil), j.Trace...)})
		default:
			return nil
		}
	}
	return &rows
}

// This projection changes independently of collection ETags. The caller
// already validated line and peer, before any message lookup.
func (api *API) smsEvidence(w http.ResponseWriter, r *http.Request, line, peer string) {
	raw := r.URL.Query()["evidence_id"]
	id, err := strconv.ParseInt(r.URL.Query().Get("evidence_id"), 10, 64)
	if err != nil || len(raw) != 1 || id <= 0 || strconv.FormatInt(id, 10) != raw[0] {
		writeError(w, 400, "invalid_argument", "Invalid message ID", "evidence_id")
		return
	}
	reader, ok := api.repository.(smsEvidenceReader)
	if !ok {
		writeError(w, 503, "unavailable", "Message details unavailable", "")
		return
	}
	data, found, err := reader.SMSEvidence(r.Context(), line, peer, id)
	if err != nil {
		api.writeInternalError(w, r, "read SMS status", err)
		return
	}
	if !found {
		writeError(w, 404, "message_not_found", "Message not found", "")
		return
	}
	out := struct {
		store.SMSEvidence
		ID         string            `json:"id"`
		Dispatches *[]dispatchResult `json:"dispatches,omitempty"`
	}{SMSEvidence: data, ID: raw[0]}
	if p, ok := auth.PrincipalFromContext(r.Context()); ok && p.IsAdmin() && p.CanAccessLine(line) && data.Direction == "incoming" {
		out.Dispatches = api.smsDispatches(line, id)
	}
	writeJSON(w, 200, out)
}
