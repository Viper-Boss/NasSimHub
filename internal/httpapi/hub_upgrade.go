package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

func nativeRoot() string {
	if os.Getenv("NASSIMHUB_NATIVE_LAYOUT") == "fnos" {
		return "/vol2/nassimhub"
	}
	return "/opt/nassimhub"
}

type githubNative struct {
	Tag     string `json:"tag_name"`
	Draft   bool   `json:"draft"`
	Preview bool   `json:"prerelease"`
	Assets  []struct {
		Name string `json:"name"`
	} `json:"assets"`
}
type hubVersion struct {
	Tag      string `json:"tag"`
	Preview  bool   `json:"preview"`
	Artifact string `json:"artifact"`
	Packaged bool   `json:"packaged"`
	URL      string `json:"url"`
}

var nativeTag = regexp.MustCompile(`^v(0|[1-9][0-9]{0,6})\.(0|[1-9][0-9]{0,6})\.(0|[1-9][0-9]{0,6})(?:-(beta|rc)\.([1-9][0-9]{0,5}))?$`)

func versionOrder(tag string) [5]int {
	var result [5]int
	m := nativeTag.FindStringSubmatch(tag)
	if m == nil {
		return result
	}
	for i := range 3 {
		result[i], _ = strconv.Atoi(m[i+1])
	}
	result[3] = map[string]int{"beta": 1, "rc": 2, "": 3}[m[4]]
	result[4], _ = strconv.Atoi(m[5])
	return result
}
func isForward(tag, current string) bool {
	a, b := versionOrder(tag), versionOrder(current)
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}
func selectNativeRelease(rows []githubNative, arch, channel string) *hubVersion {
	var found *hubVersion
	for _, row := range rows {
		if row.Draft || !nativeTag.MatchString(row.Tag) || row.Preview != strings.Contains(row.Tag, "-") || channel != "beta" && row.Preview || found != nil && !isForward(row.Tag, found.Tag) {
			continue
		}
		name := "nassimhub-linux-" + arch + ".tgz"
		has := map[string]bool{}
		for _, a := range row.Assets {
			has[a.Name] = true
		}
		found = &hubVersion{row.Tag, row.Preview, name, has[name] && has[name+".sig"], repositoryURL + "/releases/tag/" + row.Tag}
	}
	return found
}
func lookupNative(ctx context.Context, channel string) (*hubVersion, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, "GET", "https://api.github.com/repos/Viper-Boss/NasSimHub/releases?per_page=50", nil)
	if e != nil {
		return nil, e
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, e := http.DefaultClient.Do(req)
	if e != nil {
		return nil, e
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, errors.New("release service unavailable")
	}
	var rows []githubNative
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&rows); err != nil {
		return nil, err
	}
	return selectNativeRelease(rows, runtime.GOARCH, channel), nil
}
func (api *API) beforeHubUpdate(ctx context.Context) error {
	h := &api.hub
	if !h.initialized() {
		return errors.New("storage unavailable")
	}
	if api.communications == nil {
		return errors.New("call state unavailable")
	}
	calls, e := api.communications.ActiveCalls(ctx)
	if e != nil || len(calls) > 0 {
		return errors.New("phone busy")
	}
	h.mu.Lock()
	if h.busy {
		h.mu.Unlock()
		return errors.New("backup busy")
	}
	h.busy = true
	h.mu.Unlock()
	return api.hubBackup(ctx)
}
func (api *API) nativeUpdate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var in struct {
		Action  string `json:"action"`
		Channel string `json:"channel"`
		Tag     string `json:"tag"`
	}
	if !decodeJSONBody(w, r, &in) {
		return
	}
	if in.Channel != "stable" && in.Channel != "beta" {
		writeError(w, 400, "invalid_argument", "请选择稳定版或测试版", "")
		return
	}
	if in.Action != "status" && in.Action != "check" && in.Action != "install" {
		writeError(w, 400, "invalid_argument", "未知操作", "")
		return
	}
	exists := regularFile
	key := exists(nativeKeyPath)
	worker := exists(nativeWorkerPath) && exists("/etc/systemd/system/multi-user.target.wants/nassimhub-native.path")
	state := map[string]any{}
	if data, e := os.ReadFile(nativeRoot() + "/native-status.json"); e == nil {
		_ = json.Unmarshal(data, &state)
	}
	current := api.nativeCurrent()
	supported := nativeSupported()
	wait := filepath.Join(api.hub.dir, "native-request.json")
	pending := exists(wait)
	result := map[string]any{"arch": runtime.GOARCH, "current": current, "trusted": key, "worker": worker, "native": supported, "managed": api.updateManager != nil, "job": state, "pending": pending}
	if in.Action == "status" {
		writeJSON(w, 200, result)
		return
	}
	var item *hubVersion
	var err error
	if tag, ready := api.updates.Load().HubReady(); ready && in.Action == "install" && tag == in.Tag && (in.Channel == "beta" || !strings.Contains(tag, "-")) {
		// Already downloaded and verified: GitHub does not have to be reachable now.
		item = &hubVersion{tag, strings.Contains(tag, "-"), "nassimhub-linux-" + runtime.GOARCH + ".tgz", true, repositoryURL + "/releases/tag/" + tag}
	} else {
		item, err = lookupNative(r.Context(), in.Channel)
	}
	if err != nil {
		writeError(w, 503, "release_unavailable", "GitHub 发布源暂不可访问或请求过于频繁", "")
		return
	}
	result["release"] = item
	newer := item != nil && nativeTag.MatchString(current) && isForward(item.Tag, current)
	result["newer"] = newer
	if in.Action == "check" {
		writeJSON(w, 200, result)
		return
	}
	if !supported || !key || !worker || !newer || !item.Packaged || item.Tag != in.Tag || pending || !api.hub.initialized() {
		writeError(w, 409, "not_ready", "升级条件已变化，请重新检查", "")
		return
	}
	if !api.updateBusy.TryLock() {
		writeError(w, 409, "busy", "另一个升级任务正在进行", "")
		return
	}
	defer api.updateBusy.Unlock()
	if api.blockManualRollout(w) {
		return
	}
	historyID := api.hub.upgrades.start("native", "", current, item.Tag, 0)
	if e := api.beforeHubUpdate(r.Context()); e != nil {
		api.hub.upgrades.failure(historyID, "backup")
		writeError(w, 409, "not_ready", "未确认通话空闲或备份失败，已取消升级", "")
		return
	}
	if queueNative(api.hub.dir, item.Tag) != nil {
		api.hub.upgrades.failure(historyID, "queue")
		writeError(w, 503, "io_error", "无法提交升级任务", "")
		return
	}
	result["pending"] = true
	writeJSON(w, 200, result)
}

func queueNative(dir, tag string) error {
	if !nativeTag.MatchString(tag) {
		return errors.New("invalid native tag")
	}
	f, e := os.CreateTemp(dir, ".upgrade-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if e = json.NewEncoder(f).Encode(map[string]any{"tag": tag, "created": time.Now().Unix()}); e == nil {
		e = f.Sync()
	}
	if err := f.Close(); err != nil || e != nil {
		return errors.Join(e, err)
	}
	return os.Link(f.Name(), filepath.Join(dir, "native-request.json"))
}
