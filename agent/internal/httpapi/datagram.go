package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/human-agent65535/modemdeck/agent/internal/datagram"
	"github.com/human-agent65535/modemdeck/agent/internal/domain"
)

// getDatagram turns this connection into one UDP port on the host network. The
// port closes with the connection, so nothing stays open without the api.
func (h *handler) getDatagram(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Upgrade") != datagram.Protocol {
		h.writeAPIError(w, http.StatusUpgradeRequired, domain.ErrorInvalidArgument, "datagram", "", "unsupported datagram protocol")
		return
	}
	port, err := strconv.ParseUint(r.URL.Query().Get("port"), 10, 16)
	if err != nil || port != 0 && port < 1024 {
		h.writeAPIError(w, http.StatusBadRequest, domain.ErrorInvalidArgument, "datagram", "port", "invalid port")
		return
	}
	if !h.datagrams.CompareAndSwap(false, true) {
		h.writeAPIError(w, http.StatusConflict, domain.ErrorUnavailable, "datagram", "", "the datagram port is already in use")
		return
	}
	defer h.datagrams.Store(false)
	relay, err := datagram.Open(uint16(port))
	if err != nil {
		h.writeAPIError(w, http.StatusServiceUnavailable, domain.ErrorUnavailable, "datagram", "", err.Error())
		return
	}
	defer relay.Close()
	conn, buffered, err := http.NewResponseController(w).Hijack()
	if err != nil {
		h.writeAPIError(w, http.StatusInternalServerError, domain.ErrorInternal, "datagram", "", err.Error())
		return
	}
	defer conn.Close()
	// The server's request timeouts still apply to a hijacked connection.
	if conn.SetDeadline(time.Time{}) != nil {
		return
	}
	if _, err := conn.Write([]byte("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: " + datagram.Protocol + "\r\n\r\n")); err != nil {
		return
	}
	relay.Serve(conn, buffered.Reader)
}
