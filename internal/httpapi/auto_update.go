// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/human-agent65535/modemdeck/internal/autoupdate"
	"github.com/human-agent65535/modemdeck/internal/rustsimbt"
	"github.com/human-agent65535/modemdeck/internal/rustsimlan"
)

const (
	nativeKeyPath    = "/etc/nassimhub/native-release.pub"
	nativeWorkerPath = "/usr/local/lib/nassimhub/nsh-native"
	// The root worker carries this marker when it can install a bundle that is
	// already in the update cache instead of downloading it a second time.
	nativeCacheMarker = "NASSIMHUB_CACHED_BUNDLE_V1"
)

func regularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func (api *API) nativeCurrent() string {
	if v, e := os.ReadFile(nativeRoot() + "/current/NATIVE_VERSION"); e == nil && nativeTag.MatchString(strings.TrimSpace(string(v))) {
		return strings.TrimSpace(string(v))
	}
	return "v" + strings.TrimPrefix(api.applicationVersion, "v")
}

func nativeSupported() bool {
	return runtime.GOOS == "linux" && (runtime.GOARCH == "arm64" || runtime.GOARCH == "amd64") && regularFile(nativeRoot()+"/current/modemdeck")
}

func readNativeKey() (ed25519.PublicKey, error) {
	file, err := os.Open(nativeKeyPath)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 4096))
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("release key is not PEM")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	key, ok := parsed.(ed25519.PublicKey)
	if !ok {
		return nil, errors.New("release key is not Ed25519")
	}
	return key, nil
}

func (api *API) nativeWorkerUsesCache() bool {
	data, err := os.ReadFile(nativeWorkerPath)
	return err == nil && len(data) < 1<<20 && strings.Contains(string(data), nativeCacheMarker)
}

func (api *API) startAutoUpdate(ctx context.Context) {
	manager, err := autoupdate.New(autoupdate.Options{
		Dir:     filepath.Join(api.hub.dir, "updates"),
		Arch:    runtime.GOARCH,
		Current: api.nativeCurrent,
		Native:  func() bool { return nativeSupported() && regularFile(nativeKeyPath) },
		Sticks: func() []autoupdate.Stick {
			if api.rustTransport == nil {
				return nil
			}
			out := []autoupdate.Stick{}
			for _, d := range api.rustTransport.List() {
				version := d.Resources.Version
				if version == 0 {
					version = d.Resources.Build
				}
				out = append(out, autoupdate.Stick{ID: d.ID, Version: version})
			}
			return out
		},
		ValidTag: nativeTag.MatchString,
		Newer:    isForward,
		HubKey:   readNativeKey,
		StickKey: func() (ed25519.PublicKey, error) { return ed25519.PublicKey(autoupdate.StickPublicKey), nil },
	})
	if err != nil {
		api.hub.event("warning", "升级缓存目录不可用，自动下载已停用")
		return
	}
	api.updates.Store(manager)
	go manager.Run(ctx)
	// An old armed pilot must never submit a package, even on restart.
	api.retirePilot()
	if api.rustTransport != nil && api.hub.dir != "" {
		worker := newFleetRollout(api, manager, filepath.Join(api.hub.dir, "updates", "fleet-rollout-v1.json"))
		api.rollout.Store(worker)
		go worker.run(ctx)
	}
	if api.hub.dir != "" && os.Getenv("NASSIMHUB_NATIVE_LAYOUT") == "fnos" {
		go api.runNativeAuto(ctx, manager)
	}
}

func (api *API) autoUpdate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	manager := api.updates.Load()
	if manager == nil {
		writeError(w, 503, "not_ready", "自动更新尚未就绪", "")
		return
	}
	var in struct {
		Action   string               `json:"action"`
		Settings *autoupdate.Settings `json:"settings"`
	}
	if !decodeJSONBody(w, r, &in) {
		return
	}
	switch in.Action {
	case "status":
	case "check", "download":
		manager.Check(in.Action == "download")
	case "settings":
		if !api.updateBusy.TryLock() {
			writeError(w, 409, "busy", "另一个升级任务正在进行", "")
			return
		}
		defer api.updateBusy.Unlock()
		if in.Settings == nil || in.Settings.InstallHub && !api.canAutoInstall() || manager.SetSettings(*in.Settings) != nil {
			writeError(w, 400, "invalid_argument", "更新设置未保存", "")
			return
		}
	default:
		writeError(w, 400, "invalid_argument", "未知操作", "")
		return
	}
	writeJSON(w, 200, struct {
		autoupdate.Status
		Current   string     `json:"current"`
		Native    bool       `json:"native"`
		Cached    bool       `json:"cached_worker"`
		Automatic nativeView `json:"automatic"`
	}{manager.Status(), api.nativeCurrent(), nativeSupported(), api.nativeWorkerUsesCache(), api.nativeAutoView()})
}

type cachedUpdate struct {
	ID, Username, Password, Manifest, Board string
	Target                                  rustsimbt.UpdateTarget
}

// errStickCurrent means that no cached package is newer than the stick.
var errStickCurrent = errors.New("stick is up to date")

type cachedReceipt struct {
	rustsimlan.UpdateReceipt
	Board string `json:"board"`
}

// installCached offers a stick the package this gateway already downloaded. A
// stick does not report its model, so a preview may try both boards: the stick
// itself refuses the wrong one. The accepted board is remembered.
func installCached(ctx context.Context, manager *autoupdate.Manager, in cachedUpdate,
	send func(context.Context, []byte, string) (rustsimlan.UpdateReceipt, error)) (cachedReceipt, error) {
	boards := manager.StickPackages(in.ID)
	if in.Manifest != "" {
		boards = []string{in.Board}
	}
	err := errStickCurrent
	for _, board := range boards {
		data, epoch, e := manager.StickPackage(board)
		if e != nil {
			err = e
			continue
		}
		if epoch <= in.Target.Installed {
			continue
		}
		var receipt rustsimlan.UpdateReceipt
		attempt, cancel := context.WithTimeout(ctx, 65*time.Second)
		receipt, err = send(attempt, data, in.Manifest)
		cancel()
		if err == nil {
			manager.Learn(in.ID, board)
			return cachedReceipt{receipt, board}, nil
		}
		// Only a refused package justifies trying the other board. A failed
		// login or an uncertain submission must never be repeated.
		if in.Manifest != "" || !errors.Is(err, rustsimlan.ErrWrongPackage) {
			break
		}
	}
	return cachedReceipt{}, err
}

func (api *API) rustCachedUpdate(w http.ResponseWriter, r *http.Request, in cachedUpdate) {
	if !secureManagementRequest(r) {
		writeError(w, 403, "rsh_https", "HTTPS required", "")
		return
	}
	manager := api.updates.Load()
	caller, scopeErr := api.callLeaseHolder(r.Context())
	if scopeErr != nil {
		writeError(w, 403, "rsh_session", "Authenticated session required", "")
		return
	}
	if manager == nil || in.ID == "" {
		writeError(w, 400, "rsh_package", "Invalid application or target", "")
		return
	}
	if !api.updateBusy.TryLock() {
		writeError(w, 409, "rsh_busy", "One stick at a time", "")
		return
	}
	defer api.updateBusy.Unlock()
	if api.blockManualRollout(w) {
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(145 * time.Second))
	receipt, err := installCached(r.Context(), manager, in, func(ctx context.Context, data []byte, manifest string) (rustsimlan.UpdateReceipt, error) {
		return api.submitStick(ctx, "cached", caller, in.ID, in.Username, in.Password, data, manifest, in.Target)
	})
	if errors.Is(err, errStickCurrent) {
		writeError(w, 409, "rsh_current", "No newer package for this stick", "")
		return
	}
	if err != nil {
		writeUpdateError(w, r.Context(), err)
		return
	}
	writeJSON(w, 200, receipt)
}
