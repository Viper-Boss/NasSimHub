package httpapi

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/human-agent65535/modemdeck/internal/rustsimlan"
)

type rustSIMLANRecord struct {
	Target    rustsimlan.Target
	Key       ed25519.PrivateKey
	RequestID string
	CheckedAt time.Time
}

type rustSIMLANView struct {
	Origin    string    `json:"origin"`
	DeviceKey string    `json:"device_key"`
	NASKey    string    `json:"nas_key"`
	RequestID string    `json:"request_id,omitempty"`
	CheckedAt time.Time `json:"checked_at,omitzero"`
}

func (record rustSIMLANRecord) view() rustSIMLANView {
	return rustSIMLANView{
		Origin: record.Target.Origin, DeviceKey: record.Target.DeviceKey,
		NASKey:    hex.EncodeToString(record.Key.Public().(ed25519.PublicKey)),
		RequestID: record.RequestID, CheckedAt: record.CheckedAt,
	}
}

var rustSIMLANStorageContext = []byte("rustsimhub-lan/v1")

func (api *API) loadRustSIMLAN(path string) (map[string]rustSIMLANRecord, error) {
	records := make(map[string]rustSIMLANRecord)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return records, nil
	}
	if err != nil {
		return nil, err
	}
	var envelope hubEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, err
	}
	plain, err := api.settingsSecrets.Open(envelope.Nonce, envelope.Payload, rustSIMLANStorageContext)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(plain, &records); err != nil {
		return nil, err
	}
	for id, record := range records {
		if record.Target.DeviceKey != id || len(record.Key) != ed25519.PrivateKeySize {
			return nil, errors.New("invalid local RustSimHub LAN profile")
		}
	}
	if records == nil {
		return make(map[string]rustSIMLANRecord), nil
	}
	return records, nil
}

func (api *API) saveRustSIMLAN(path string, records map[string]rustSIMLANRecord) error {
	plain, err := json.Marshal(records)
	if err != nil {
		return err
	}
	nonce, ciphertext, err := api.settingsSecrets.Seal(plain, rustSIMLANStorageContext)
	if err != nil {
		return err
	}
	return writeHomeSIMJSON(path, hubEnvelope{Nonce: nonce, Payload: ciphertext})
}

func (api *API) rustSIMLAN(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var in struct {
		Action string `json:"action"`
		rustsimlan.Target
	}
	if !decodeJSONBodyWithLimit(w, r, &in, 2<<10) {
		return
	}
	dir, ok := api.homeSIMDataDirectory()
	if !ok || api.settingsSecrets == nil {
		writeError(w, http.StatusServiceUnavailable, "lan_unavailable", "Local pairing storage unavailable", "")
		return
	}
	if !api.rustSIMLANLock.TryLock() {
		writeError(w, http.StatusConflict, "lan_busy", "Another pairing operation is running", "")
		return
	}
	defer api.rustSIMLANLock.Unlock()

	path := filepath.Join(dir, "rustsimhub-lan.json")
	records, err := api.loadRustSIMLAN(path)
	storageError := func() {
		writeError(w, http.StatusServiceUnavailable, "lan_storage", "Could not read or write local pairing state", "")
	}
	if err != nil {
		storageError()
		return
	}
	if in.Action == "list" {
		nodes := make([]rustSIMLANView, 0, len(records))
		for _, record := range records {
			nodes = append(nodes, record.view())
		}
		writeJSON(w, http.StatusOK, map[string]any{"devices": nodes})
		return
	}

	record, found := records[in.DeviceKey]
	ctx, cancel := context.WithTimeout(r.Context(), 18*time.Second)
	defer cancel()
	switch in.Action {
	case "request":
		target, err := rustsimlan.ParseTarget(in.Origin, in.DeviceKey, in.Certificate)
		if err != nil {
			writeError(w, http.StatusBadRequest, "lan_invalid", "Check address and public key", "")
			return
		}
		in.DeviceKey = target.DeviceKey
		record, found = records[in.DeviceKey]
		if !found {
			if len(records) >= 16 {
				writeError(w, http.StatusConflict, "lan_limit", "Pairing limit reached", "")
				return
			}
			_, key, err := ed25519.GenerateKey(nil)
			if err != nil {
				storageError()
				return
			}
			record.Key = key
		}
		record.Target = target
		// Retain this key before contacting the stick, even if the reply is lost.
		records[in.DeviceKey] = record
		if err := api.saveRustSIMLAN(path, records); err != nil {
			storageError()
			return
		}
		if err := rustsimlan.Check(ctx, target, record.Key); err == nil {
			record.CheckedAt = time.Now().UTC()
			record.RequestID = ""
		} else if !errors.Is(err, rustsimlan.ErrDenied) {
			writeRustSIMLANError(w, err)
			return
		} else {
			record.RequestID, err = rustsimlan.Request(ctx, target, record.Key)
			if err != nil {
				writeRustSIMLANError(w, err)
				return
			}
			record.CheckedAt = time.Time{}
		}
	case "check":
		if !found {
			writeError(w, http.StatusNotFound, "lan_missing", "Pairing record not found", "")
			return
		}
		if err := rustsimlan.Check(ctx, record.Target, record.Key); err != nil {
			writeRustSIMLANError(w, err)
			return
		}
		record.CheckedAt = time.Now().UTC()
		record.RequestID = ""
	case "remove":
		delete(records, in.DeviceKey)
		if err := api.saveRustSIMLAN(path, records); err != nil {
			storageError()
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	default:
		writeError(w, http.StatusBadRequest, "lan_invalid", "Unknown pairing action", "")
		return
	}
	records[in.DeviceKey] = record
	if err := api.saveRustSIMLAN(path, records); err != nil {
		storageError()
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"device": record.view()})
}

func writeRustSIMLANError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, rustsimlan.ErrTrust):
		writeError(w, http.StatusBadGateway, "lan_trust", "The device identity did not match", "")
	case errors.Is(err, rustsimlan.ErrDenied):
		writeError(w, http.StatusConflict, "lan_denied", "Open the pairing window or approve the request on the stick", "")
	case errors.Is(err, rustsimlan.ErrProtocol):
		writeError(w, http.StatusBadGateway, "lan_protocol", "Unsupported or invalid device response", "")
	default:
		writeError(w, http.StatusBadGateway, "lan_connect", "Could not connect using the provided HTTPS trust settings", "")
	}
}
