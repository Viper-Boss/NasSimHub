package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/human-agent65535/modemdeck/internal/updatecheck"
	"github.com/human-agent65535/modemdeck/internal/updaterclient"
)

const (
	applicationName = "NAS猫窝 NasSimHub"
	repositoryURL   = "https://github.com/Viper-Boss/NasSimHub"
	licenseName     = "PolyForm Noncommercial 1.0.0 / AGPL-3.0"
	licenseURL      = repositoryURL + "/blob/main/LICENSE"
	noticesURL      = repositoryURL + "/blob/main/THIRD_PARTY_NOTICES.md"
)

type aboutResponse struct {
	Name          string `json:"name"`
	Version       string `json:"version"`
	RepositoryURL string `json:"repository_url"`
	LicenseName   string `json:"license_name"`
	LicenseURL    string `json:"license_url"`
	NoticesURL    string `json:"notices_url"`
}

type versionResponse struct {
	Version string `json:"version"`
}

func (api *API) version(response http.ResponseWriter, _ *http.Request) {
	response.Header().Set("Cache-Control", "no-store")
	response.Header().Set("Cloudflare-CDN-Cache-Control", "no-store")
	writeJSON(response, http.StatusOK, versionResponse{
		Version: api.applicationVersion,
	})
}

func (api *API) about(response http.ResponseWriter, _ *http.Request) {
	writeJSON(response, http.StatusOK, aboutResponse{
		Name:          applicationName,
		Version:       api.applicationVersion,
		RepositoryURL: repositoryURL,
		LicenseName:   licenseName,
		LicenseURL:    licenseURL,
		NoticesURL:    noticesURL,
	})
}

func (api *API) updateCheck(response http.ResponseWriter, request *http.Request) {
	if api.updateChecker == nil {
		writeJSON(response, http.StatusOK, updatecheck.Result{
			Status:         updatecheck.StatusUnavailable,
			CurrentVersion: api.applicationVersion,
			CheckedAt:      time.Now().UTC().Format(time.RFC3339),
			ErrorCode:      "update_checker_unavailable",
		})
		return
	}
	ctx := request.Context()
	if request.URL.Query().Get("refresh") == "1" {
		ctx = updatecheck.WithRefresh(ctx)
		// Asked by a person, so the peer networks are asked too, before the
		// channel answers -- briefly: a gateway that is online answers in a
		// second or two, and the page should not wait on the ones that are
		// not. What arrives later reaches the channel on the next round.
		if api.releasePeers != nil {
			roundCtx, cancel := context.WithTimeout(ctx, releaseRefreshWindow+2*time.Second)
			api.releasePeers.Round(roundCtx, releaseRefreshWindow)
			cancel()
		}
	}
	writeJSON(response, http.StatusOK, api.updateChecker.Check(ctx))
}

func (api *API) updateApply(response http.ResponseWriter, request *http.Request) {
	if api.updateManager == nil {
		writeError(response, http.StatusServiceUnavailable, "updater_unavailable", "Automatic updates are unavailable for this deployment", "")
		return
	}
	var input updatecheck.ApplyRequest
	if !decodeJSONBody(response, request, &input) {
		return
	}
	if api.hub.initialized() {
		if e := api.beforeHubUpdate(request.Context()); e != nil {
			writeError(response, 409, "backup_unavailable", "无法确认通话空闲或备份失败，升级已取消", "")
			return
		}
	}
	operation, err := api.updateManager.Apply(request.Context(), input)
	switch {
	case errors.Is(err, updaterclient.ErrHardwareConfirmationRequired):
		writeError(response, http.StatusConflict, "hardware_confirmation_required", "Hardware update confirmation is required", "confirm_hardware")
	case errors.Is(err, updaterclient.ErrOperationRunning):
		writeError(response, http.StatusConflict, "update_in_progress", "A software update is already running", "")
	case err != nil:
		writeError(response, http.StatusServiceUnavailable, "updater_unavailable", "The software update could not be started", "")
	default:
		api.hub.upgrades.managed(operation, api.applicationVersion)
		writeJSON(response, http.StatusAccepted, operation)
	}
}

func (api *API) updateStatus(response http.ResponseWriter, request *http.Request) {
	if api.updateManager == nil {
		writeError(response, http.StatusServiceUnavailable, "updater_unavailable", "Automatic updates are unavailable for this deployment", "")
		return
	}
	operation, err := api.updateManager.Status(request.Context())
	if err != nil {
		writeError(response, http.StatusServiceUnavailable, "updater_unavailable", "The software update status is unavailable", "")
		return
	}
	api.hub.upgrades.managed(operation, "")
	writeJSON(response, http.StatusOK, operation)
}

func normalizedApplicationVersion(value string) string {
	if normalized := strings.TrimSpace(value); normalized != "" {
		return normalized
	}
	return "dev"
}

// updateDownloader and updatePreferencesSetter are what an updater offers
// beyond apply and status. Optional, and discovered by assertion, so a
// deployment whose updater predates them reports "unsupported" rather than
// failing to build.
type updateDownloader interface {
	Download(context.Context) (updatecheck.Download, error)
}

type updatePreferencesSetter interface {
	SetPreferences(context.Context, updatecheck.Preferences) (updatecheck.Preferences, error)
}

func (api *API) updateDownload(response http.ResponseWriter, request *http.Request) {
	downloader, ok := api.updateManager.(updateDownloader)
	if !ok {
		writeError(response, http.StatusServiceUnavailable, "download_unsupported", "This deployment cannot download updates ahead of installing them", "")
		return
	}
	download, err := downloader.Download(request.Context())
	switch {
	case errors.Is(err, updaterclient.ErrNothingToDownload):
		writeError(response, http.StatusConflict, "update_not_available", "There is no installable update to download", "")
	case errors.Is(err, updaterclient.ErrDownloadUnsupported):
		writeError(response, http.StatusServiceUnavailable, "download_unsupported", "This deployment cannot download updates ahead of installing them", "")
	case err != nil:
		writeError(response, http.StatusServiceUnavailable, "updater_unavailable", "The download could not be started", "")
	default:
		writeJSON(response, http.StatusAccepted, download)
	}
}

func (api *API) updatePreferences(response http.ResponseWriter, request *http.Request) {
	setter, ok := api.updateManager.(updatePreferencesSetter)
	if !ok {
		writeError(response, http.StatusServiceUnavailable, "download_unsupported", "This deployment has no update preferences", "")
		return
	}
	if request.Method != http.MethodPut {
		response.Header().Set("Allow", http.MethodPut)
		writeError(response, http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed", "")
		return
	}
	var input updatecheck.Preferences
	if !decodeJSONBody(response, request, &input) {
		return
	}
	saved, err := setter.SetPreferences(request.Context(), input)
	if err != nil {
		writeError(response, http.StatusServiceUnavailable, "updater_unavailable", "The update preferences could not be saved", "")
		return
	}
	writeJSON(response, http.StatusOK, saved)
}
