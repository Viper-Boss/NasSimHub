package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/human-agent65535/modemdeck/internal/rustsimbt"
)

func (api *API) rustSimHubTransport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if api.rustTransport == nil {
		writeError(w, 503, "rsh_unavailable", "RustSimHub transport is unavailable", "")
		return
	}
	var in struct {
		Action          string          `json:"action"`
		ID              string          `json:"id"`
		Code            string          `json:"code"`
		Paths           rustsimbt.Paths `json:"paths"`
		ImportBluetooth bool            `json:"import_bluetooth"`
	}
	if !decodeJSONBodyWithLimit(w, r, &in, 4096) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 28*time.Second)
	defer cancel()
	switch in.Action {
	case "list":
		writeJSON(w, 200, map[string]any{"devices": api.rustTransport.List()})
	case "discover":
		writeJSON(w, 200, map[string]any{"routes": rustsimbt.DiscoverNetwork(ctx)})
	case "pair":
		var credential *rustsimbt.Credential
		if in.ImportBluetooth {
			if api.rustSimHubBluetooth == nil {
				writeError(w, 400, "rsh_invalid", "No existing Bluetooth profiles", "")
				return
			}
			configs, e := rustsimbt.LoadPeerConfigs(api.rustSimHubBluetooth.profiles)
			if e == nil {
				for _, c := range configs {
					if strings.EqualFold(c.Peer, in.Paths.Bluetooth) {
						key := c.Credential
						credential = &key
						break
					}
				}
			}
			if credential == nil {
				writeError(w, 400, "rsh_invalid", "No matching Bluetooth profile", "")
				return
			}
		}
		d, e := api.rustTransport.Add(ctx, in.Paths, in.Code, credential)
		if e != nil {
			code := "rsh_pair_failed"
			if errors.Is(e, rustsimbt.ErrUnknown) {
				code = "rsh_unknown"
			} else if errors.Is(e, rustsimbt.ErrAlreadyPaired) {
				code = "rsh_duplicate"
			}
			writeError(w, 409, code, "RustSimHub pairing could not be confirmed", "")
			return
		}
		writeJSON(w, 200, map[string]any{"device": d})
	case "remove":
		if e := api.rustTransport.Remove(in.ID); e != nil {
			writeError(w, 409, "rsh_busy", "Cannot remove an active device", "")
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	case "paths":
		device, e := api.rustTransport.UpdatePaths(ctx, in.ID, in.Paths)
		if e != nil {
			writeError(w, 409, "rsh_pair_failed", "No authenticated path or a call is active", "")
			return
		}
		writeJSON(w, 200, map[string]any{"device": device})
	default:
		writeError(w, 400, "rsh_invalid", "Invalid action", "")
	}
}
