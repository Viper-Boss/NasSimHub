package httpapi

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/store"
)

func TestIterationOrderAcrossNativeTransition(t *testing.T) {
	for _, pair := range [][2]string{{"v1.219.0", "v1.16.0-rc.9"}, {"v1.220.0", "v1.219.0"}, {"v1.1000.0", "v1.999.0"}, {"v1.219.0", "v1.219.0-rc.2"}} {
		if !isForward(pair[0], pair[1]) || isForward(pair[1], pair[0]) || isForward(pair[0], pair[0]) {
			t.Fatal(pair)
		}
	}
}

func TestHubReleaseSelection(t *testing.T) {
	var rows []githubNative
	err := json.Unmarshal([]byte(`[{"tag_name":"v1.16.0-rc.3","prerelease":true},{"tag_name":"v1.15.10","assets":[{"name":"nassimhub-linux-arm64.tgz"},{"name":"nassimhub-linux-arm64.tgz.sig"}]},{"tag_name":"v1.15.2"},{"tag_name":"v10.0.1","draft":true},{"tag_name":"v1.16.3/extra"}]`), &rows)
	if err != nil {
		t.Fatal(err)
	}
	if a := selectNativeRelease(rows, "arm64", "stable"); a == nil || !a.Packaged || a.Tag != "v1.15.10" {
		t.Fatal(a)
	}
	if a := selectNativeRelease(rows, "amd64", "stable"); a.Packaged {
		t.Fatal("wrong arch")
	}
	if a := selectNativeRelease(rows, "arm64", "beta"); a.Tag != "v1.16.0-rc.3" || a.Packaged {
		t.Fatal(a)
	}
	if isForward("v1.15.0-rc.3", "v1.15.0") || isForward("v1.15.0", "v1.15.0") || !isForward("v1.15.0", "v1.15.0-beta.10") {
		t.Fatal("semver")
	}
}

func TestHubSIMPoliciesAndChanges(t *testing.T) {
	a, _, _, _ := scheduledSMSTestAPI(t)
	h := &a.hub
	h.dir, _ = a.homeSIMDataDirectory()
	h.ready = true
	h.options = hubDefaults()
	h.options.Zone = "UTC"
	r := newHomeSIMJSONRequest("PUT", "/api/v1/settings/hub/data?key=sim-assets", strings.NewReader(`{"revision":0,"value":{"cards":[{"id":"line:a","quietStart":23,"quietEnd":7},{"id":"line:b","manualCalls":true},{"id":"line:c","pauseForward":true}]}}`))
	w := httptest.NewRecorder()
	a.hubData(w, r)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	night := time.Date(2026, 1, 1, 23, 15, 0, 0, time.UTC)
	day := night.Add(8 * time.Hour)
	if !a.pausedForLine("a", false, night) || a.pausedForLine("a", false, day) || !a.pausedForLine("b", true, day) || a.pausedForLine("b", false, day) || !a.pausedForLine("c", false, day) || a.pausedForLine("c", true, day) {
		t.Fatal("line scopes or hour boundaries")
	}
	lines := []store.LineSummary{{DeviceIMEI: "test-device", ICCID: "test-card"}}
	if len(h.observeSIM(lines)) != 0 {
		t.Fatal("initial observation must not warn")
	}
	lines[0].ICCID = "replacement"
	if len(h.observeSIM(lines)) != 1 || len(h.observeSIM(lines)) != 0 {
		t.Fatal("change not deduped")
	}
	blob, _ := json.Marshal(h.journal)
	if strings.Contains(string(blob), "test-device") || strings.Contains(string(blob), "replacement") {
		t.Fatal("raw identifier")
	}
	m := store.Message{Peer: "10086", Direction: "incoming", Content: "当前话费余额为 8.90元"}
	if amount, ok := carrierBalance(m); !ok || amount != 8.9 {
		t.Fatal("balance")
	}
	m.Peer = "100861234"
	if _, ok := carrierBalance(m); ok {
		t.Fatal("unrecognized sender")
	}
}

func TestHubQuietOutbox(t *testing.T) {
	a, _, _, _ := scheduledSMSTestAPI(t)
	h := &a.hub
	h.dir, _ = a.homeSIMDataDirectory()
	opt := hubDefaults()
	opt.Quiet = true
	opt.Zone = "UTC"
	opt.Channel = "missing"
	now := time.Date(2026, 1, 1, 23, 0, 0, 0, time.UTC)
	h.enqueueNotice(opt, []string{"network down"}, now)
	a.flushNotices(t.Context(), opt, now)
	if len(h.journal.Pending) != 1 || h.journal.Pending[0].Failures != 0 {
		t.Fatal("dropped during quiet hours")
	}
	day := now.Add(9 * time.Hour)
	a.flushNotices(t.Context(), opt, day)
	a.flushNotices(t.Context(), opt, day.Add(time.Second))
	if h.journal.Pending[0].Failures != 1 {
		t.Fatal("retry should wait")
	}
	clone := hubRuntime{dir: h.dir}
	clone.load()
	if len(clone.journal.Pending) != 1 || clone.journal.Pending[0].Failures != 1 {
		t.Fatal("not durable")
	}
	opt.Channel = "changed"
	a.flushNotices(t.Context(), opt, day.Add(time.Hour))
	if len(h.journal.Pending) != 0 {
		t.Fatal("retained for new destination")
	}
}

type fleetRepo struct {
	Repository
	user store.User
}

func (f *fleetRepo) User(context.Context, string) (store.User, error) { return f.user, nil }
func (f *fleetRepo) MessageThreads(context.Context, store.ThreadQuery) ([]store.MessageThread, error) {
	return []store.MessageThread{{Peer: "example", LastContent: "local fixture", ICCID: "do not share"}}, nil
}
func (f *fleetRepo) Contacts(context.Context, store.ContactQuery) ([]store.Contact, error) {
	return []store.Contact{{DisplayName: "fixture", Notes: "private note", Phones: []store.ContactPhone{{OriginalNumber: "test-number"}}}}, nil
}

func TestHubFleetGrantIsolation(t *testing.T) {
	a, _, _, actor := scheduledSMSTestAPI(t)
	a.hub.dir, _ = a.homeSIMDataDirectory()
	a.hub.ready = true
	a.applicationVersion = "1.15.0"
	repo := &fleetRepo{Repository: a.repository, user: store.User{ID: actor.UserID, Enabled: true, Role: auth.RoleAdmin}}
	a.repository = repo
	admin := func(body string, want int) string {
		req := newHomeSIMJSONRequest("POST", "/api/v1/settings/hub/fleet", strings.NewReader(body))
		w := httptest.NewRecorder()
		a.fleetAdmin(w, req.WithContext(auth.ContextWithPrincipal(t.Context(), actor)))
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
		var data struct{ Key string }
		_ = json.Unmarshal(w.Body.Bytes(), &data)
		return data.Key
	}
	view := func(key string, read bool, want int) string {
		r := httptest.NewRequest("GET", sharePath, nil)
		r.Header.Set("Authorization", "NasHub "+key)
		if read {
			r.Header.Set("X-NasHub-Content", "requested")
		}
		w := httptest.NewRecorder()
		a.shareFleet(w, r)
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	admin(`{"action":"issue"}`, 403)
	actor.Role = auth.RoleAdmin
	k := admin(`{"action":"issue"}`, 200)
	if k == "" || strings.Contains(view(k, true, 200), "local fixture") {
		t.Fatal("unexpected scope")
	}
	fresh := admin(`{"action":"issue","messages":true}`, 200)
	view(k, true, 401)
	if strings.Contains(view(fresh, false, 200), "local fixture") {
		t.Fatal("status leaked messages")
	}
	result := view(fresh, true, 200)
	if !strings.Contains(result, "local fixture") || strings.Contains(result, "do not share") || strings.Contains(result, "test-number") {
		t.Fatal("wrong data scope")
	}
	data, err := os.ReadFile(filepath.Join(a.hub.dir, "hub-fleet.json"))
	if err != nil || strings.Contains(string(data), fresh) {
		t.Fatal("storage")
	}
	fresh = admin(`{"action":"issue","messages":true,"contacts":true}`, 200)
	req := httptest.NewRequest("GET", sharePath, nil)
	req.Header.Set("Authorization", "NasHub "+fresh)
	req.Header.Set("X-NasHub-Content", "contacts")
	w := httptest.NewRecorder()
	a.shareFleet(w, req)
	directory := w.Body.String()
	if w.Code != 200 || strings.Contains(directory, "local fixture") || strings.Contains(directory, "private note") || !strings.Contains(directory, "test-number") {
		t.Fatal("directory permissions")
	}
	repo.user.Enabled = false
	view(fresh, true, 401)
	repo.user.Enabled = true
	admin(`{"action":"revoke"}`, 200)
	view(fresh, false, 401)
	for _, bad := range []string{"http://host", "https://name@host", "https://host/path", "https://127.0.0.1", "https://[::1]", "https://host?q=1", "https://169.254.169.254"} {
		if _, e := fleetURL(bad); e == nil {
			t.Fatal(bad)
		}
	}
	if _, e := fleetURL("https://192.168.1.9:7577/"); e != nil {
		t.Fatal(e)
	}
}

func TestHubEMMCWear(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "mmcblk1", "device")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, v := range [][3]string{{"0x00 0xff", "0x00", "unknown"}, {"0x01 0x07", "0x01", "normal"}, {"0x09 0x03", "0x01", "warn"}, {"0x01 0x03", "0x02", "warn"}, {"0x01 0x0b", "0x01", "critical"}, {"0xff", "0x03", "critical"}} {
		for i, k := range []string{"life_time", "pre_eol_info"} {
			if err := os.WriteFile(filepath.Join(dir, k), []byte(v[i]), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if got := emmcWear(root); got != v[2] {
			t.Errorf("%v: %s", v, got)
		}
	}
}
func TestHubHealthMinimalReport(t *testing.T) {
	api, _, _, _ := scheduledSMSTestAPI(t)
	for _, deep := range []bool{false, true} {
		w := httptest.NewRecorder()
		api.hubDiagnose(w, httptest.NewRequest("POST", "/", nil), deep)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "pending") || strings.Contains(w.Body.String(), "iccid") {
			t.Fatal("unexpected diagnostics")
		}
	}
}
