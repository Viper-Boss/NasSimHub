// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"slices"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/store"
)

type communicationReport struct {
	From   int64           `json:"from"`
	To     int64           `json:"to"`
	Lines  []store.AIStats `json:"lines"`
	Alerts *int            `json:"alerts,omitempty"`
}

func validAISchedule(p aiPreferences) bool {
	if len(p.Zone) > 80 || p.Zone == "" || p.Zone == "Local" || strings.Contains(p.Zone, "..") {
		return false
	}
	if _, e := time.LoadLocation(p.Zone); e != nil {
		return false
	}
	for _, v := range []string{p.At, p.QuietStart, p.QuietEnd} {
		if _, e := time.Parse("15:04", v); e != nil || len(v) != 5 {
			return false
		}
	}
	return !p.Enabled || len(p.Lines) > 0
}
func aiReportDue(p aiPreferences, now time.Time, last string) string {
	if !p.Enabled || !validAISchedule(p) {
		return ""
	}
	zone, _ := time.LoadLocation(p.Zone)
	local := now.In(zone)
	day, clock := local.Format(time.DateOnly), local.Format("15:04")
	if clock < p.At {
		day = local.AddDate(0, 0, -1).Format(time.DateOnly)
	}
	if day <= last {
		return ""
	}
	start, end := p.QuietStart, p.QuietEnd
	if start < end && clock >= start && clock < end || start > end && (clock >= start || clock < end) {
		return ""
	}
	return day
}
func (api *API) makeAIReport(ctx context.Context, p auth.Principal, prefs aiPreferences, now time.Time) (communicationReport, error) {
	var lines []string
	for _, id := range prefs.Lines {
		if p.CanAccessLine(id) {
			lines = append(lines, id)
		}
	}
	if len(lines) == 0 {
		return communicationReport{}, errAIDenied
	}
	p.AllowedLineIDs = lines
	start := now.Add(-24 * time.Hour)
	stats, e := api.repository.(aiStore).AIReport(auth.ContextWithPrincipal(ctx, p), start, now)
	report := communicationReport{From: start.UnixMilli(), To: now.UnixMilli(), Lines: stats}
	if p.IsAdmin() {
		n := 0
		for _, event := range api.operationNotices() {
			if (event.Kind == "offline" || event.Kind == "system") && event.At >= report.From && event.At < report.To {
				n++
			}
		}
		report.Alerts = &n
	}
	return report, e
}
func (api *API) visibleReport(p auth.Principal, pref aiPreferences, row store.AIRecord) *communicationReport {
	var report communicationReport
	if !pref.Enabled || len(row.Report) == 0 || api.aiOpen("report/"+p.UserID, row.Report, &report) != nil {
		return nil
	}
	if !p.IsAdmin() {
		report.Alerts = nil
	}
	report.Lines = slices.DeleteFunc(report.Lines, func(item store.AIStats) bool {
		return !p.CanAccessLine(item.Line) || !slices.Contains(pref.Lines, item.Line)
	})
	// A saved report may predate revocation of just one permission.
	for i := range report.Lines {
		s := &report.Lines[i]
		if !p.Allows(s.Line, auth.Calls) {
			s.Missed = 0
		}
		if !p.Allows(s.Line, auth.SMS) {
			s.Important = 0
		}
		if !p.Allows(s.Line, auth.Recordings) {
			s.Notes = 0
		}
	}
	if len(report.Lines) == 0 {
		return nil
	}
	return &report
}
func (api *API) reportNotice(ctx context.Context, p auth.Principal) *store.DailyItem {
	var pref aiPreferences
	a, e := api.aiLoad(ctx, p.UserID, &pref)
	if e != nil {
		return nil
	}
	r := api.visibleReport(p, pref, a)
	if r == nil {
		return nil
	}
	return &store.DailyItem{Kind: "report", ID: "daily-" + a.Scheduled, At: r.To}
}
func (api *API) dailyReports(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		api.generateReports(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
func (api *API) generateReports(ctx context.Context, now time.Time) {
	repo, ok := api.repository.(aiStore)
	if !ok || api.settingsSecrets == nil {
		return
	}
	users, e := repo.AIReportUsers(ctx)
	if e != nil || len(users) == 0 {
		return
	}
	var accounts []store.User
	for _, user := range users {
		if ctx.Err() != nil {
			return
		}
		var pref aiPreferences
		row, e := api.aiLoad(ctx, user, &pref)
		if e != nil {
			continue
		}
		due := aiReportDue(pref, now, row.Scheduled)
		if due == "" {
			continue
		}
		if accounts == nil {
			accounts, e = repo.Users(ctx)
			if e != nil {
				return
			}
		}
		for _, u := range accounts {
			if u.ID != user || !u.Enabled {
				continue
			}
			// Do not backfill slots from before this account enabled reports.
			zone, _ := time.LoadLocation(pref.Zone)
			slot, err := time.ParseInLocation("2006-01-02 15:04", due+" "+pref.At, zone)
			if err != nil || slot.UnixMilli() < pref.Since {
				continue
			}
			p := auth.Principal{UserID: u.ID, Role: u.Role, AllowedLineIDs: u.LineIDs, LinePermissions: u.LinePermissions}
			report, e := api.makeAIReport(ctx, p, pref, now)
			if e != nil {
				continue
			}
			data, e := api.aiSeal("report/"+user, report)
			if e == nil && repo.AISaveReport(ctx, user, row.Version, due, data) == nil {
				api.publishDurableChange()
			}
		}
	}
}
