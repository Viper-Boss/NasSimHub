package rustsimusb

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"time"
)

const BridgeSocket = "/run/nassimhub-rustsimhub-usb/bridge.sock"

// Controller has the same physical operations in a native installation and
// in a container whose host owns the serial device.
type Controller interface {
	Scan(context.Context) (Scan, error)
	Bind(context.Context, Selection) (Device, error)
}

type bridge struct{ client *http.Client }

func Configured(dataDirectory, socket string) (Controller, error) {
	if socket == "" {
		return New(dataDirectory), nil
	}
	if socket != BridgeSocket {
		return nil, errors.New("invalid RustSimHub USB bridge socket")
	}
	dialer := &net.Dialer{Timeout: 2 * time.Second}
	return &bridge{client: &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socket)
		},
		DisableKeepAlives: true,
	}, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

type bridgeReply struct {
	Scan   *Scan   `json:"scan,omitempty"`
	Device *Device `json:"device,omitempty"`
	Error  string  `json:"error,omitempty"`
}

func (b *bridge) request(ctx context.Context, method, path string, body []byte) (bridgeReply, error) {
	r, err := http.NewRequestWithContext(ctx, method, "http://rustsimhub-usb"+path, bytes.NewReader(body))
	if err != nil {
		return bridgeReply{}, err
	}
	response, err := b.client.Do(r)
	if err != nil {
		return bridgeReply{}, ErrUnreachable
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return bridgeReply{}, ErrUnreachable
	}
	var reply bridgeReply
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&reply); err != nil {
		return bridgeReply{}, ErrUnreachable
	}
	switch reply.Error {
	case "":
		return reply, nil
	case "changed":
		return reply, ErrChanged
	case "busy":
		return reply, ErrBusy
	case "proof":
		return reply, ErrProof
	default:
		return reply, ErrUnreachable
	}
}

func (b *bridge) Scan(ctx context.Context) (Scan, error) {
	reply, err := b.request(ctx, http.MethodGet, "/scan", nil)
	if err != nil {
		return Scan{}, err
	}
	if reply.Scan == nil {
		return Scan{}, ErrUnreachable
	}
	return *reply.Scan, nil
}

func (b *bridge) Bind(ctx context.Context, input Selection) (Device, error) {
	data, err := json.Marshal(input)
	if err != nil {
		return Device{}, err
	}
	reply, err := b.request(ctx, http.MethodPost, "/bind", data)
	if err != nil {
		return Device{}, err
	}
	if reply.Device == nil {
		return Device{}, ErrUnreachable
	}
	return *reply.Device, nil
}

func bridgeError(err error) string {
	switch {
	case errors.Is(err, ErrChanged):
		return "changed"
	case errors.Is(err, ErrBusy):
		return "busy"
	case errors.Is(err, ErrProof):
		return "proof"
	default:
		return "unavailable"
	}
}

func bridgeHandler(controller Controller) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /scan", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 27*time.Second)
		defer cancel()
		scan, err := controller.Scan(ctx)
		if err != nil {
			writeBridge(w, bridgeReply{Error: bridgeError(err)})
			return
		}
		writeBridge(w, bridgeReply{Scan: &scan})
	})
	mux.HandleFunc("POST /bind", func(w http.ResponseWriter, r *http.Request) {
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512))
		decoder.DisallowUnknownFields()
		var input Selection
		if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 27*time.Second)
		defer cancel()
		device, err := controller.Bind(ctx, input)
		if err != nil {
			writeBridge(w, bridgeReply{Error: bridgeError(err)})
			return
		}
		writeBridge(w, bridgeReply{Device: &device})
	})
	return mux
}

func writeBridge(w http.ResponseWriter, reply bridgeReply) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(reply)
}
