// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/store"
)

type dailyStore interface {
	DailyCommunications(context.Context, string, string) ([]store.DailyItem, error)
	DailyRecordingLines(context.Context, []string) (map[string]string, error)
	DailyReads(context.Context, []string) (map[string]bool, error)
}

func (api *API) daily(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok || isMobileRequest(r) {
		writeError(w, 403, "permission_denied", "Web account required", "")
		return
	}
	var in struct {
		Action string   `json:"action"`
		Query  string   `json:"query"`
		Read   []string `json:"read"`
	}
	if !decodeJSONBodyWithLimit(w, r, &in, 16<<10) {
		return
	}
	in.Query = strings.TrimSpace(in.Query)
	if (in.Action != "activity" && in.Action != "notices" && in.Action != "search") || (in.Action == "search") != (in.Query != "") || utf8.RuneCountInString(in.Query) > 100 || len(in.Read) > 200 || (in.Action != "notices" && len(in.Read) > 0) {
		writeError(w, 400, "invalid_argument", "Invalid daily request", "")
		return
	}
	repo, ok := api.repository.(dailyStore)
	if !ok {
		writeError(w, 503, "unavailable", "Daily data unavailable", "")
		return
	}
	rows, err := repo.DailyCommunications(r.Context(), in.Action, in.Query)
	if err != nil {
		api.writeInternalError(w, r, "daily data", err)
		return
	}
	if in.Action == "search" && secureManagementRequest(r) {
		if board, boardErr := api.recordingBoardFor(r.Context(), p); boardErr == nil {
			count := 0
			for _, n := range board.Notes {
				if excerpt, matched := matchSnippet(n.Transcript, strings.ToLower(in.Query)); matched {
					rows = append(rows, store.DailyItem{Kind: "recording", ID: n.Segment, Line: n.Line, Title: n.Call, Detail: excerpt, At: n.At})
					count++
					if count == 5 {
						break
					}
				}
			}
		}
	}
	if in.Action == "search" && p.IsAdmin() {
		more, err := api.searchExtras(r.Context(), repo, in.Query)
		if err != nil {
			api.writeInternalError(w, r, "search extras", err)
			return
		}
		rows = append(rows, more...)
	}
	if in.Action == "notices" {
		if report:=api.reportNotice(r.Context(),p);report!=nil{rows=append(rows,*report)}
		if p.IsAdmin() {
			rows = append(rows, api.operationNotices()...)
			rows = append(rows, chatNotices()...)
		}
		rows, err = noticeFeed(r.Context(), repo, rows, in.Read)
		if err != nil {
			api.writeInternalError(w, r, "notice list", err)
			return
		}
	}
	writeJSON(w, 200, map[string]any{"items": rows})
}

func noticeFeed(ctx context.Context, repo dailyStore, items []store.DailyItem, requested []string) ([]store.DailyItem, error) {
	seen := map[string]bool{}
	rows := make([]store.DailyItem, 0, len(items))
	slices.SortStableFunc(items, func(a, b store.DailyItem) int {
		if a.At > b.At {
			return -1
		}
		if a.At < b.At {
			return 1
		}
		return 0
	})
	for _, row := range items {
		digest := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%s\x00%d", row.Kind, row.Line, row.ID, row.At)))
		row.Token = hex.EncodeToString(digest[:16])
		if seen[row.Token] {
			continue
		}
		seen[row.Token] = true
		rows = append(rows, row)
		if len(rows) == 200 {
			break
		}
	}
	var mark []string
	for _, token := range requested {
		if seen[token] {
			mark = append(mark, token)
		}
	}
	read, err := repo.DailyReads(ctx, mark)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].Read = read[rows[i].Token]
	}
	return rows, nil
}

func (api *API) operationNotices() []store.DailyItem {
	var rows []store.DailyItem
	api.hub.mu.Lock()
	events := slices.Clone(api.hub.journal.Events)
	api.hub.mu.Unlock()
	for _, event := range events {
		if event.Level == "info" {
			continue
		}
		kind := "system"
		if strings.Contains(event.Text, "离线") || strings.Contains(event.Text, "连接失败") || strings.Contains(event.Text, "未检测到通信线路") {
			kind = "offline"
		}
		rows = append(rows, store.DailyItem{Kind: kind, ID: event.Text, Title: event.Text, Detail: event.Level, At: event.At})
		if len(rows) >= 60 {
			break
		}
	}
	entries, _ := api.hub.upgrades.snapshot()
	count := 0
	for _, e := range entries {
		if e.Finished <= 0 {
			continue
		}
		rows = append(rows, store.DailyItem{Kind: "upgrade", ID: e.ID, Title: e.To, Detail: e.Status, At: e.Finished})
		count++
		if count == 20 {
			break
		}
	}
	return rows
}

func matchSnippet(text, lower string) (string, bool) {
	clean := strings.ToLower(text)
	at := strings.Index(clean, lower)
	if at < 0 {
		return "", false
	}
	pos := utf8.RuneCountInString(clean[:at])
	runes := []rune(text)
	return string(runes[max(0, pos-22):min(len(runes), pos+utf8.RuneCountInString(lower)+36)]), true
}

// Both sources are administrator-only. A note also needs a surviving
// recording on a currently authorized line. Never return a whole transcript.
func (api *API) searchExtras(ctx context.Context, repo dailyStore, term string) ([]store.DailyItem, error) {
	lower := strings.ToLower(term)
	var rows []store.DailyItem
	notes := api.hubInbox()
	ids := make([]string, 0, len(notes))
	for _, n := range notes {
		if n.Segment != "" && n.Call != "" {
			ids = append(ids, n.Segment)
		}
	}
	lines, err := repo.DailyRecordingLines(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, n := range notes {
		if n.Segment == "" || lines[n.Segment] == "" {
			continue
		}
		if excerpt, ok := matchSnippet(n.Transcript+" "+n.Summary, lower); ok {
			rows = append(rows, store.DailyItem{Kind: "recording", ID: n.Segment, Line: lines[n.Segment], Title: n.Call, Detail: excerpt, At: n.At})
			if len(rows) == 5 {
				break
			}
		}
	}
	nknChatMessages.mu.Lock()
	messages := slices.Clone(nknChatMessages.mem)
	nknChatMessages.mu.Unlock()
	found := 0
	for i := len(messages) - 1; i >= 0 && found < 5; i-- {
		m := messages[i]
		if excerpt, ok := matchSnippet(m.Text, lower); ok {
			rows = append(rows, store.DailyItem{Kind: "chat", ID: m.ID, Title: m.Peer, Detail: excerpt, At: m.Ts * 1000})
			found++
		}
	}
	return rows, nil
}
