// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/human-agent65535/modemdeck/internal/rustsimlan"
)

const stickReleaseAPI = "https://api.github.com/repos/Viper-Boss/RustSimHub/releases"

var (
	stickPackageName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._+-]{0,126}\.rshapp$`)
	stickReleaseTag  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._+-]{0,95}$`)
	stickPreviewTag  = regexp.MustCompile(`(?i)(^|[._+-])(preview|alpha|beta|nightly|rc|dev)([0-9._+-]|$)`)
	stickDigest      = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	errStickCatalog  = errors.New("stick release unavailable")
)

type stickAsset struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	State  string `json:"state"`
	Digest string `json:"digest"`
}
type stickRelease struct {
	Tag     string       `json:"tag_name"`
	Draft   bool         `json:"draft"`
	Preview bool         `json:"prerelease"`
	Assets  []stickAsset `json:"assets"`
}

type stickPackage struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Tag     string `json:"tag"`
	Size    int64  `json:"size"`
	Digest  string `json:"digest"`
	assetID int64
}

func stickPackages(rows []stickRelease) []stickPackage {
	out := []stickPackage{}
	for _, r := range rows {
		if r.Draft || r.Preview || !stickReleaseTag.MatchString(r.Tag) || stickPreviewTag.MatchString(r.Tag) {
			continue
		}
		for _, a := range r.Assets {
			if a.ID <= 0 || a.State != "uploaded" || a.Size < 76 || a.Size > rustsimlan.MaxUpdateBytes || !stickPackageName.MatchString(a.Name) || !stickDigest.MatchString(a.Digest) {
				continue
			}
			out = append(out, stickPackage{Key: strconv.FormatInt(a.ID, 10) + "-" + a.Digest[7:], Name: a.Name, Tag: r.Tag, Size: a.Size, Digest: a.Digest, assetID: a.ID})
			if len(out) >= 64 {
				return out
			}
		}
	}
	return out
}

// GitHub can return a single signed CDN redirect for the binary. Never
// forward the NAS request, cookies, owner credentials or a caller URL.
func stickRedirect(req *http.Request, via []*http.Request) error {
	if len(via) != 1 || via[0].Header.Get("Accept") != "application/octet-stream" || req.URL.Scheme != "https" || req.URL.User != nil || req.URL.Opaque != "" {
		return errStickCatalog
	}
	switch req.URL.Host {
	case "release-assets.githubusercontent.com", "objects.githubusercontent.com":
		req.Header.Del("Referer")
		return nil
	default:
		return errStickCatalog
	}
}

func stickGet(ctx context.Context, c *http.Client, assetID int64, limit int64) ([]byte, error) {
	path, accept := stickReleaseAPI+"?per_page=30", "application/vnd.github+json"
	if assetID > 0 {
		path = stickReleaseAPI + "/assets/" + strconv.FormatInt(assetID, 10)
		accept = "application/octet-stream"
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
	if e != nil {
		return nil, e
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "NasSimHub-stick-catalog")
	resp, e := c.Do(req)
	if e != nil {
		return nil, e
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength > limit {
		return nil, errStickCatalog
	}
	data, e := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if e != nil || int64(len(data)) > limit {
		return nil, errStickCatalog
	}
	return data, nil
}

func stickCatalog(ctx context.Context, c *http.Client, key string) ([]stickPackage, []byte, error) {
	raw, e := stickGet(ctx, c, 0, 4<<20)
	if e != nil {
		return nil, nil, e
	}
	var releases []stickRelease
	if json.Unmarshal(raw, &releases) != nil || releases == nil {
		return nil, nil, errStickCatalog
	}
	packages := stickPackages(releases)
	if key == "" {
		return packages, nil, nil
	}
	// Re-read the release on every fetch. An asset replacement invalidates
	// the selection. Only IDs parsed from that response can enter stickGet.
	for _, p := range packages {
		if p.Key != key {
			continue
		}
		data, e := stickGet(ctx, c, p.assetID, p.Size)
		if e != nil || int64(len(data)) != p.Size || string(data[:8]) != "RSHAPP01" {
			return nil, nil, errStickCatalog
		}
		digest := sha256.Sum256(data)
		if "sha256:"+hex.EncodeToString(digest[:]) != p.Digest {
			return nil, nil, errStickCatalog
		}
		return nil, data, nil
	}
	return nil, nil, errStickCatalog
}

func (api *API) rustStickCatalog(w http.ResponseWriter, r *http.Request, fetch bool, key string) {
	if !secureManagementRequest(r) {
		writeError(w, 403, "rsh_https", "HTTPS required", "")
		return
	}
	if fetch != (key != "") || len(key) > 96 {
		writeError(w, 400, "rsh_package", "Invalid selection", "")
		return
	}
	if !api.updateBusy.TryLock() {
		writeError(w, 409, "rsh_busy", "Update busy", "")
		return
	}
	defer api.updateBusy.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 24*time.Second)
	defer cancel()
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 64 << 10}, CheckRedirect: stickRedirect, Timeout: 24 * time.Second}
	packages, data, e := stickCatalog(ctx, client, key)
	if e != nil {
		writeError(w, 502, "rsh_catalog", "Release check failed", "")
		return
	}
	if !fetch {
		writeJSON(w, 200, map[string]any{"packages": packages})
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}
