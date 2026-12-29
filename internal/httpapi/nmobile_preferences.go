// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sync"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/store"
)

type chatPreference struct {
	Peer   string `json:"peer"`
	Draft  string `json:"draft"`
	Pinned bool   `json:"pinned"`
}
type chatPreferences struct {
	Revision string           `json:"revision"`
	Threads  []chatPreference `json:"threads"`
}

var chatPrefLock sync.Mutex
var chatAddress = regexp.MustCompile(`^[^[:space:][:cntrl:]]+[.][a-fA-F0-9]{64}$`)

func (api *API) chatPreferences(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok || !p.IsAdmin() || p.UserID == "" || isMobileRequest(r) || !secureManagementRequest(r) {
		writeError(w, 403, "permission_denied", "Secure administrator session required", "")
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, 405, "method_not_allowed", "POST required", "")
		return
	}
	var in struct {
		Action string `json:"action"`
		chatPreferences
	}
	if !decodeJSONBodyWithLimit(w, r, &in, 192<<10) {
		return
	}
	if in.Action != "read" && in.Action != "save" || len(in.Threads) > 32 {
		writeError(w, 400, "invalid_argument", "Invalid preferences", "")
		return
	}
	seen := map[string]bool{}
	for _, row := range in.Threads {
		if len(row.Peer) > 200 || !chatAddress.MatchString(row.Peer) || seen[row.Peer] || len(row.Draft) > nknChatMaxText || (!row.Pinned && row.Draft == "") {
			writeError(w, 400, "invalid_argument", "Invalid thread", "")
			return
		}
		seen[row.Peer] = true
	}
	dir, ok := api.nknChatDirectory()
	if !ok || api.settingsSecrets == nil {
		writeError(w, 503, "unavailable", "Storage unavailable", "")
		return
	}
	key := fmt.Sprintf("preferences-%x", sha256.Sum256([]byte(p.UserID)))
	path := filepath.Join(dir, key+".json")
	scope := "nmobile/" + key
	chatPrefLock.Lock()
	defer chatPrefLock.Unlock()
	current := chatPreferences{Threads: []chatPreference{}}
	raw, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) || err == nil && (api.aiOpen(scope, raw, &current) != nil || current.Revision == "") {
		writeError(w, 503, "unavailable", "Cannot open preferences", "")
		return
	}
	if in.Action == "save" {
		if in.Revision != current.Revision {
			writeError(w, 409, "conflict", "Preferences changed in another window", "")
			return
		}
		current = in.chatPreferences
		current.Revision = nknChatNewID() + nknChatNewID()
		if current.Threads == nil {
			current.Threads = []chatPreference{}
		}
		sealed, e := api.aiSeal(scope, current)
		if e != nil || writeHomeSIMJSON(path, json.RawMessage(sealed)) != nil {
			writeError(w, 503, "unavailable", "Cannot save preferences", "")
			return
		}
	}
	writeJSON(w, 200, current)
}

func chatDigest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }
func chatNoticeID(m nknChatMessage) string {
	if m.Dir != "in" || m.ID == "" {
		return ""
	}
	return chatDigest([]byte(m.Peer + "\x00" + m.ID))
}
func chatNotices() []store.DailyItem {
	nknChatMessages.mu.Lock()
	defer nknChatMessages.mu.Unlock()
	var result []store.DailyItem
	for i := len(nknChatMessages.mem) - 1; i >= 0 && len(result) < 20; i-- {
		m := nknChatMessages.mem[i]
		if id := chatNoticeID(m); id != "" {
			result = append(result, store.DailyItem{Kind: "chat", ID: id, Title: "nMobile", At: m.Ts * 1000})
		}
	}
	return result
}
