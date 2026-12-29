package httpapi

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	nkn "github.com/nknorg/nkn-sdk-go"

	"github.com/human-agent65535/modemdeck/internal/direct"
	"github.com/human-agent65535/modemdeck/internal/store"
)

// DirectService connects paired NAS to each other (internal/direct).
type DirectService interface {
	SetRelay(direct.Relay)
	ReceiveRelay(address string, data []byte) bool
	Status(context.Context) (direct.Status, error)
	Configure(context.Context, direct.Settings) error
	StartPairing(code string) error
	CancelPairing()
	SavePeer(context.Context, store.DirectPeer) error
	RemovePeer(context.Context, string) error
	Messages(context.Context, int) ([]store.DirectMessage, int, error)
	ReadMessages(context.Context) error
	DeleteMessages(ctx context.Context, peerID, messageID string) error
}

type directMessageResponse struct {
	PeerID     string    `json:"peer_id"`
	MessageID  string    `json:"message_id"`
	PeerName   string    `json:"peer_name"`
	Kind       string    `json:"kind"`
	Line       string    `json:"line"`
	Sender     string    `json:"sender"`
	Body       string    `json:"body"`
	OccurredAt time.Time `json:"occurred_at"`
	Read       bool      `json:"read"`
}

func (api *API) directAvailable(w http.ResponseWriter) bool {
	w.Header().Set("Cache-Control", "no-store")
	if api.direct == nil {
		writeError(w, http.StatusServiceUnavailable, "direct_unavailable", "NAS 直连不可用", "")
		return false
	}
	return true
}

func (api *API) directSettings(w http.ResponseWriter, r *http.Request) {
	if !api.directAvailable(w) {
		return
	}
	switch r.Method {
	case http.MethodGet:
	case http.MethodPut:
		var next direct.Settings
		if !decodeJSONBody(w, r, &next) || api.directFailed(w, r, api.direct.Configure(r.Context(), next)) {
			return
		}
	default:
		w.Header().Set("Allow", "GET, PUT")
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Only GET and PUT are supported", "")
		return
	}
	api.writeDirectStatus(w, r)
}

func (api *API) directProbe(w http.ResponseWriter, r *http.Request) {
	probe, ok := api.direct.(interface {
		Probe(context.Context, string) error
	})
	if !ok {
		writeError(w, 503, "direct_unavailable", "NAS 直连不可用", "")
		return
	}
	var in struct {
		ID string `json:"id"`
	}
	if !decodeJSONBody(w, r, &in) {
		return
	}
	err := probe.Probe(r.Context(), in.ID)
	switch {
	case errors.Is(err, direct.ErrProbeBusy):
		writeError(w, 429, "route_busy", "请稍后再试", "")
	case errors.Is(err, direct.ErrDisabled), errors.Is(err, direct.ErrInvalid):
		api.directFailed(w, r, err)
	case err != nil:
		writeError(w, 504, "route_unavailable", "未收到配对设备的应答", "")
	default:
		api.writeDirectStatus(w, r)
	}
}

func (api *API) writeDirectStatus(w http.ResponseWriter, r *http.Request) {
	status, err := api.direct.Status(r.Context())
	if err != nil {
		api.writeInternalError(w, r, "read direct connection status", err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (api *API) directPairing(w http.ResponseWriter, r *http.Request) {
	if !api.directAvailable(w) {
		return
	}
	switch r.Method {
	case http.MethodPost:
		var input struct {
			Code string `json:"code"`
		}
		if !decodeJSONBody(w, r, &input) || api.directFailed(w, r, api.direct.StartPairing(input.Code)) {
			return
		}
	case http.MethodDelete:
		api.direct.CancelPairing()
	default:
		w.Header().Set("Allow", "POST, DELETE")
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Only POST and DELETE are supported", "")
		return
	}
	api.writeDirectStatus(w, r)
}

func (api *API) directPeers(w http.ResponseWriter, r *http.Request) {
	if !api.directAvailable(w) {
		return
	}
	var input struct {
		ID         string   `json:"id"`
		Name       string   `json:"name"`
		ShareSMS   bool     `json:"share_sms"`
		ShareCalls bool     `json:"share_calls"`
		LineIDs    []string `json:"line_ids"`
	}
	switch r.Method {
	case http.MethodPut:
		if !decodeJSONBody(w, r, &input) || api.directFailed(w, r, api.direct.SavePeer(r.Context(), store.DirectPeer{
			ID: input.ID, Name: input.Name, ShareSMS: input.ShareSMS, ShareCalls: input.ShareCalls, LineIDs: input.LineIDs,
		})) {
			return
		}
	case http.MethodDelete:
		if api.directFailed(w, r, api.direct.RemovePeer(r.Context(), r.URL.Query().Get("id"))) {
			return
		}
	default:
		w.Header().Set("Allow", "PUT, DELETE")
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Only PUT and DELETE are supported", "")
		return
	}
	api.writeDirectStatus(w, r)
}

// directMessages lists what paired NAS sent here, POST marks it read, and
// DELETE removes one message or, without a name, all of them.
func (api *API) directMessages(w http.ResponseWriter, r *http.Request) {
	if !api.directAvailable(w) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		messages, unread, err := api.direct.Messages(r.Context(), 100)
		if err != nil {
			api.writeInternalError(w, r, "read messages from paired NAS", err)
			return
		}
		list := make([]directMessageResponse, 0, len(messages))
		for _, m := range messages {
			list = append(list, directMessageResponse{
				m.PeerID, m.MessageID, m.PeerName, m.Kind, m.LineLabel, m.Sender, m.Body, m.OccurredAt, m.Read,
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{"messages": list, "unread": unread})
		return
	case http.MethodPost:
		if api.directFailed(w, r, api.direct.ReadMessages(r.Context())) {
			return
		}
	case http.MethodDelete:
		query := r.URL.Query()
		peer, id := query.Get("peer"), query.Get("id")
		if (peer == "") != (id == "") {
			writeError(w, http.StatusBadRequest, "invalid_argument", "peer and id belong together", "id")
			return
		}
		if api.directFailed(w, r, api.direct.DeleteMessages(r.Context(), peer, id)) {
			return
		}
	default:
		w.Header().Set("Allow", "GET, POST, DELETE")
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Only GET, POST and DELETE are supported", "")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (api *API) directFailed(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, direct.ErrInvalidCode):
		writeError(w, http.StatusUnprocessableEntity, "direct_code_invalid", err.Error(), "code")
	case errors.Is(err, direct.ErrInvalid):
		writeError(w, http.StatusUnprocessableEntity, "direct_settings_invalid", err.Error(), "")
	case errors.Is(err, direct.ErrDisabled):
		writeError(w, http.StatusConflict, "direct_disabled", err.Error(), "")
	case errors.Is(err, direct.ErrTooManyPeers):
		writeError(w, http.StatusConflict, "direct_too_many_peers", err.Error(), "")
	case errors.Is(err, store.ErrDirectPeerNotFound):
		writeError(w, http.StatusNotFound, "direct_peer_not_found", "没有这台配对的 NAS", "id")
	default:
		api.writeInternalError(w, r, "change direct connections", err)
	}
	return true
}

// receiveDirect passes on what a paired NAS sent over NKN. The sender proves
// itself with the pairing's own keys, not with its NKN address.
func (api *API) receiveDirect(message *nkn.Message) bool {
	return api.direct != nil && message != nil && message.Encrypted && api.direct.ReceiveRelay(message.Src, message.Data)
}

const directAddressLifetime = time.Minute

// nknDirectRelay lends this gateway's NKN identity to direct connections.
type nknDirectRelay struct {
	api *API

	mu      sync.Mutex
	address string
	checked time.Time
}

// Address looks the address up in the background: connecting can take long.
func (relay *nknDirectRelay) Address() string {
	relay.mu.Lock()
	defer relay.mu.Unlock()
	if time.Since(relay.checked) > directAddressLifetime {
		relay.checked = time.Now()
		go func() {
			address := ""
			if link, err := relay.api.releasePeers.nknLink(); err == nil {
				address = link.self
			}
			relay.mu.Lock()
			relay.address = address
			relay.mu.Unlock()
		}()
	}
	return relay.address
}

func (relay *nknDirectRelay) Send(ctx context.Context, to string, data []byte) error {
	sent := make(chan error, 1)
	go func() {
		link, err := relay.api.releasePeers.nknLink()
		if err == nil {
			err = link.send([]string{to}, data)
		}
		sent <- err
	}()
	select {
	case err := <-sent:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}
