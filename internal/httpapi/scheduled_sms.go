package httpapi

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/phone"
	_ "modernc.org/sqlite"
)

// A separate, private queue: the main store owns its own schema and migration
// checks. Only routing metadata is indexed. The settings key protects numbers
// and text, bound to an immutable task, author, SIM and delivery instant.
type scheduledSMSInput struct {
	RequestID string    `json:"request_id"`
	LineID    string    `json:"line_id"`
	To        string    `json:"to"`
	Content   string    `json:"content"`
	SendAt    time.Time `json:"send_at"`
}

type scheduledSMSJob struct {
	scheduledSMSInput
	ID     string `json:"id"`
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
	owner  string
}

var scheduledSMSKey = regexp.MustCompile(`^[A-Za-z0-9_-]{12,100}$`)

const scheduledSMSColumns = "id, owner, request_id, line_id, due, state, reason, nonce, payload"

func (api *API) openScheduledSMS(ctx context.Context) (*sql.DB, error) {
	dir, ok := api.homeSIMDataDirectory()
	if !ok || api.settingsSecrets == nil {
		return nil, errors.New("SMS schedule storage not configured")
	}
	api.scheduledSMSMu.Lock()
	defer api.scheduledSMSMu.Unlock()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "scheduled-sms.db")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = file.Close(); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(3000)&_txlock=immediate&_pragma=synchronous(FULL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS jobs (
        id TEXT PRIMARY KEY, owner TEXT NOT NULL, request_id TEXT NOT NULL,
        line_id TEXT NOT NULL, due INTEGER NOT NULL, state TEXT NOT NULL,
        reason TEXT NOT NULL DEFAULT '', claimed INTEGER,
        nonce BLOB NOT NULL, payload BLOB NOT NULL, UNIQUE(owner,request_id));
        CREATE INDEX IF NOT EXISTS scheduled_due ON jobs(state,due)`); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func (job scheduledSMSJob) associated() []byte {
	return []byte(fmt.Sprintf("sms/v1:%q:%q:%q:%q:%d", job.ID, job.owner, job.RequestID, job.LineID, job.SendAt.UnixMilli()))
}

func (api *API) readScheduledSMS(row interface{ Scan(...any) error }) (scheduledSMSJob, error) {
	var job scheduledSMSJob
	var nonce, payload []byte
	var due int64
	if err := row.Scan(&job.ID, &job.owner, &job.RequestID, &job.LineID, &due, &job.State, &job.Reason, &nonce, &payload); err != nil {
		return job, err
	}
	job.SendAt = time.UnixMilli(due).UTC()
	raw, err := api.settingsSecrets.Open(nonce, payload, job.associated())
	if err != nil {
		return job, err
	}
	var body [2]string
	if err = json.Unmarshal(raw, &body); err != nil {
		return job, err
	}
	job.To, job.Content = body[0], body[1]
	return job, nil
}

func (api *API) scheduledSMS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok {
		writeError(w, 403, "permission_denied", "An authenticated account is required", "")
		return
	}
	db, err := api.openScheduledSMS(ctx)
	if err != nil {
		writeError(w, 503, "schedule_unavailable", "Schedule storage is unavailable", "")
		return
	}
	defer db.Close()
	switch r.Method {
	case http.MethodGet:
		rows, err := db.QueryContext(ctx, "SELECT "+scheduledSMSColumns+` FROM jobs WHERE owner=?
            ORDER BY CASE state WHEN 'sending' THEN 0 WHEN 'pending' THEN 1 ELSE 2 END,
            CASE WHEN state='pending' THEN due ELSE -due END`, principal.UserID)
		if err != nil {
			api.writeInternalError(w, r, "list scheduled messages", err)
			return
		}
		defer rows.Close()
		items := make([]scheduledSMSJob, 0)
		for rows.Next() {
			job, err := api.readScheduledSMS(rows)
			if err != nil {
				api.writeInternalError(w, r, "read scheduled message", err)
				return
			}
			if principal.CanAccessLine(job.LineID) {
				items = append(items, job)
			}
		}
		if err := rows.Err(); err != nil {
			api.writeInternalError(w, r, "list scheduled messages", err)
			return
		}
		writeJSON(w, 200, map[string]any{"items": items})
	case http.MethodPost:
		var input scheduledSMSInput
		if !decodeJSONBody(w, r, &input) {
			return
		}
		input.RequestID, ok = commandRequestID(w, r, input.RequestID)
		if !ok {
			return
		}
		input.LineID = strings.TrimSpace(input.LineID)
		input.Content = strings.TrimSpace(input.Content)
		input.To = strings.TrimSpace(input.To)
		input.SendAt = input.SendAt.UTC().Truncate(time.Millisecond)
		if !scheduledSMSKey.MatchString(input.RequestID) || input.Content == "" || utf8.RuneCountInString(input.Content) > 1600 || input.LineID == "" || len(input.LineID) > maxIdentifierLength || len(input.To) > maxPhoneLength {
			writeError(w, 400, "invalid_argument", "Invalid scheduled message", "")
			return
		}
		if !api.requireLineAccess(w, r, input.LineID) {
			return
		}
		if api.communications == nil {
			writeError(w, 503, "communications_unavailable", "Live communications are unavailable", "")
			return
		}
		lines, err := api.repository.Lines(ctx)
		if err != nil {
			api.writeInternalError(w, r, "validate scheduled message line", err)
			return
		}
		valid := false
		for _, line := range lines {
			if line.ID == input.LineID {
				address, err := phone.ParseDestination(input.To, line.HomeCountryISO)
				if err != nil {
					writeError(w, 400, "invalid_argument", "Invalid recipient", "to")
					return
				}
				input.To = address.Dial
				valid = true
				break
			}
		}
		if !valid {
			writeError(w, 404, "line_not_found", "Line not found", "line_id")
			return
		}
		if err := api.enqueueScheduledSMS(w, r, db, principal.UserID, input); err != nil {
			api.writeInternalError(w, r, "enqueue scheduled message", err)
		}
	case http.MethodDelete:
		var input struct {
			ID string `json:"id"`
		}
		if !decodeJSONBody(w, r, &input) {
			return
		}
		var line string
		err := db.QueryRowContext(ctx, "SELECT line_id FROM jobs WHERE id=? AND owner=?", input.ID, principal.UserID).Scan(&line)
		if errors.Is(err, sql.ErrNoRows) || err == nil && !principal.CanAccessLine(line) {
			writeError(w, 404, "not_found", "Scheduled message not found", "id")
			return
		}
		if err != nil {
			api.writeInternalError(w, r, "find scheduled message", err)
			return
		}
		// A concurrent worker can win the pending -> sending transition.
		result, err := db.ExecContext(ctx, "UPDATE jobs SET state='canceled',claimed=? WHERE id=? AND owner=? AND state='pending'", time.Now().UnixMilli(), input.ID, principal.UserID)
		if err != nil {
			api.writeInternalError(w, r, "cancel scheduled message", err)
			return
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			writeError(w, 409, "schedule_started", "Message is no longer pending", "id")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.Header().Set("Allow", "GET, POST, DELETE")
		writeError(w, 405, "method_not_allowed", "Only GET, POST and DELETE are supported", "")
	}
}

// BEGIN IMMEDIATE serializes retries and duplicate booking from other tabs,
// including independent service instances pointing at the same volume.
func (api *API) enqueueScheduledSMS(w http.ResponseWriter, r *http.Request, db *sql.DB, owner string, in scheduledSMSInput) error {
	ctx := r.Context()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, "SELECT "+scheduledSMSColumns+` FROM jobs WHERE owner=? AND
        (request_id=? OR (line_id=? AND due=? AND state IN ('pending','sending'))) ORDER BY request_id=? DESC`,
		owner, in.RequestID, in.LineID, in.SendAt.UnixMilli(), in.RequestID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		previous, err := api.readScheduledSMS(rows)
		if err != nil {
			return err
		}
		if previous.LineID == in.LineID && previous.SendAt.Equal(in.SendAt) && previous.Content == in.Content && previous.To == in.To {
			writeJSON(w, http.StatusCreated, previous)
			return nil
		}
		if previous.RequestID == in.RequestID {
			writeError(w, 409, "schedule_conflict", "Request already used with different parameters", "request_id")
			return nil
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	now := time.Now().UTC()
	if in.SendAt.Before(now.Add(5*time.Second)) || in.SendAt.After(now.AddDate(1, 0, 0)) {
		writeError(w, 400, "invalid_schedule_time", "Choose a time between 5 seconds and a year from now", "send_at")
		return nil
	}
	var pending int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM jobs WHERE owner=? AND state='pending'", owner).Scan(&pending); err != nil {
		return err
	}
	if pending >= 100 {
		writeError(w, 429, "schedule_full", "Too many pending messages", "")
		return nil
	}
	job := scheduledSMSJob{scheduledSMSInput: in, ID: rand.Text(), owner: owner, State: "pending"}
	body, err := json.Marshal([2]string{job.To, job.Content})
	if err != nil {
		return err
	}
	nonce, payload, err := api.settingsSecrets.Seal(body, job.associated())
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO jobs(id,owner,request_id,line_id,due,state,nonce,payload)
        VALUES(?,?,?,?,?,'pending',?,?)`, job.ID, owner, in.RequestID, in.LineID, in.SendAt.UnixMilli(), nonce, payload); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, job)
	return nil
}
