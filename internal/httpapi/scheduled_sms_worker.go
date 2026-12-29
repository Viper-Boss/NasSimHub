package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/communication"
	"github.com/human-agent65535/modemdeck/internal/license"
	"github.com/human-agent65535/modemdeck/internal/store"
)

// StartScheduledSMS starts one worker per API. SQLite, not this process, owns
// the dispatch claim. The browser can close as soon as creation is confirmed.
func (api *API) StartScheduledSMS(ctx context.Context) {
	if _, ok := api.homeSIMDataDirectory(); !ok || api.settingsSecrets == nil || api.communications == nil {
		return
	}
	api.scheduledSMSOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			var db *sql.DB
			defer func() {
				if db != nil {
					db.Close()
				}
			}()
			var warned bool
			for ctx.Err() == nil {
				var err error
				if db == nil {
					db, err = api.openScheduledSMS(ctx)
				}
				if err == nil {
					err = api.runScheduledSMS(ctx, db, time.Now().UTC())
				}
				if err != nil && ctx.Err() == nil {
					if !warned {
						api.logger.Error("scheduled SMS worker could not update the queue", "error", err)
					}
					warned = true
					if db != nil {
						db.Close()
						db = nil
					}
				} else {
					warned = false
				}
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	})
}

func (api *API) runScheduledSMS(ctx context.Context, db *sql.DB, now time.Time) error {
	// A lost acknowledgement may mean the modem already sent the message.
	// Never retry a previously claimed task, even after process death.
	if _, err := db.ExecContext(ctx, `UPDATE jobs SET state='uncertain',reason='interrupted',claimed=?
        WHERE state='sending' AND claimed<?`, now.UnixMilli(), now.Add(-2*time.Minute).UnixMilli()); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM jobs WHERE state NOT IN ('pending','sending') AND COALESCE(claimed,due)<?`, now.AddDate(0, 0, -30).UnixMilli()); err != nil {
		return err
	}
	for i := 0; i < 10 && ctx.Err() == nil; i++ {
		job, err := api.readScheduledSMS(db.QueryRowContext(ctx, `UPDATE jobs SET state='sending',claimed=?
            WHERE id=(SELECT id FROM jobs WHERE state='pending' AND due<=? ORDER BY due,id LIMIT 1)
            AND state='pending' RETURNING `+scheduledSMSColumns, now.UnixMilli(), now.UnixMilli()))
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		state, reason := "failed", "expired"
		if now.Sub(job.SendAt) <= 10*time.Minute {
			sendCtx, cancel := context.WithTimeout(ctx, 40*time.Second)
			state, reason = api.dispatchScheduledSMS(sendCtx, job)
			cancel()
		}
		// A graceful shutdown must not discard a known result.
		finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		_, err = db.ExecContext(finishCtx, "UPDATE jobs SET state=?,reason=? WHERE id=? AND state='sending'", state, reason, job.ID)
		cancel()
		if err != nil {
			return err
		}
		if state == "submitted" {
			api.publishDurableChange()
		}
		// Busy modems can take tens of seconds per request.
		if current := time.Now().UTC(); current.After(now) {
			now = current
		}
	}
	return nil
}

func (api *API) dispatchScheduledSMS(ctx context.Context, job scheduledSMSJob) (string, string) {
	source, ok := api.repository.(interface {
		Users(context.Context) ([]store.User, error)
	})
	if !ok || api.communications == nil {
		return "failed", "unavailable"
	}
	users, err := source.Users(ctx)
	if err != nil {
		return "failed", "unavailable"
	}
	var sender auth.Principal
	for _, user := range users {
		if user.ID == job.owner && user.Enabled {
			sender = auth.Principal{UserID: user.ID, Username: user.Username, Role: user.Role, AllowedLineIDs: user.LineIDs, LinePermissions: user.LinePermissions}.For(auth.SMS)
			break
		}
	}
	if sender.UserID == "" || !sender.CanAccessLine(job.LineID) {
		return "failed", "permission_denied"
	}
	ctx = auth.ContextWithPrincipal(ctx, sender)
	// Match immediate SMS anti-fraud accounting on the dispatch date.
	if !api.licensedFeature(ctx, license.FeatureSMSSend) {
		guard, ok := api.messageGuardStore()
		if !ok || guard.Attempt(job.To) {
			return "failed", "fraud_guard"
		}
	}
	// A server-owned command ID also protects against queue restore from a
	// backup when the existing communication ledger already has the result.
	_, err = api.communications.SendMessage(ctx, communication.SendMessageInput{
		RequestID: reservedInternalRequestIDPrefix + "scheduled_" + job.ID,
		LineID:    job.LineID, Number: job.To, Text: job.Content,
	})
	if err != nil {
		reason := communicationErrorClass(err)
		switch reason {
		case "internal", "unavailable", "conflict", "verification_failed":
			return "uncertain", reason
		default:
			return "failed", reason
		}
	}
	return "submitted", ""
}
