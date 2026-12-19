package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/store"
)

// The only inter-gateway operation is reading a reduced snapshot. This key
// is not a login, session, mobile credential or general purpose proxy.
const sharePath = "/api/v1/settings/hub/snapshot"

type fleetPeer struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	URL   string `json:"url"`
	Token string `json:"token,omitempty"`
	CA    string `json:"ca,omitempty"`
}
type fleetBook struct {
	Owner              string
	Digest             []byte
	Messages, Contacts bool
	Peers              []fleetPeer
}
type fleetLine struct {
	ID     string  `json:"id"`
	Label  string  `json:"label"`
	State  string  `json:"state"`
	Dial   bool    `json:"dial"`
	Signal *uint32 `json:"signal"`
}
type fleetText struct {
	Name  string `json:"name"`
	Phone string `json:"phone"`
	Text  string `json:"text,omitempty"`
	At    string `json:"at,omitempty"`
}
type fleetView struct {
	Version  string      `json:"version"`
	Active   bool        `json:"active"`
	Lines    []fleetLine `json:"lines"`
	Messages []fleetText `json:"messages"`
	Contacts []fleetText `json:"contacts"`
}
type fleetResult struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	URL      string     `json:"url"`
	Snapshot *fleetView `json:"snapshot"`
}

func (api *API) fleetBook() (fleetBook, error) {
	var b fleetBook
	if api.settingsSecrets == nil || !api.hub.initialized() {
		return b, errors.New("no key")
	}
	data, e := os.ReadFile(filepath.Join(api.hub.dir, "hub-fleet.json"))
	if os.IsNotExist(e) {
		return b, nil
	}
	if e != nil {
		return b, e
	}
	var enc hubEnvelope
	if e = json.Unmarshal(data, &enc); e != nil {
		return b, e
	}
	plain, e := api.settingsSecrets.Open(enc.Nonce, enc.Payload, []byte("hub-fleet-v1"))
	if e != nil {
		return b, e
	}
	e = json.Unmarshal(plain, &b)
	return b, e
}
func (api *API) saveFleet(b fleetBook) error {
	data, e := json.Marshal(b)
	if e != nil {
		return e
	}
	nonce, payload, e := api.settingsSecrets.Seal(data, []byte("hub-fleet-v1"))
	if e != nil {
		return e
	}
	return writeHomeSIMJSON(filepath.Join(api.hub.dir, "hub-fleet.json"), hubEnvelope{nonce, payload})
}
func (api *API) shareFleet(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	reject := func() { writeError(w, 401, "invalid_share", "未授权的网关", "") }
	if api.cloned() || r.Method != "GET" || r.URL.RawQuery != "" {
		reject()
		return
	}
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "NasHub ")
	if !strings.HasPrefix(token, "nsh1_") || len(token) > 128 {
		reject()
		return
	}
	book, e := api.fleetBook()
	sum := sha256.Sum256([]byte(token))
	if e != nil || book.Owner == "" || subtle.ConstantTimeCompare(book.Digest, sum[:]) != 1 {
		reject()
		return
	}
	users, ok := api.repository.(interface {
		User(context.Context, string) (store.User, error)
	})
	if !ok {
		reject()
		return
	}
	u, e := users.User(r.Context(), book.Owner)
	if e != nil || !u.Enabled || u.Role != auth.RoleAdmin || u.ID != book.Owner {
		reject()
		return
	}
	ctx := auth.ContextWithPrincipal(r.Context(), auth.Principal{UserID: u.ID, Role: u.Role})
	content := r.Header.Get("X-NasHub-Content")
	writeJSON(w, 200, api.fleetSnapshot(ctx, content == "requested" && book.Messages, (content == "requested" || content == "contacts") && book.Contacts))
}
func (api *API) fleetSnapshot(ctx context.Context, msg, contacts bool) fleetView {
	s := fleetView{Version: api.applicationVersion, Lines: []fleetLine{}}
	if api.communications != nil {
		if status, e := api.communications.Status(ctx); e == nil {
			s.Active = status.Connected
			for _, l := range status.Lines {
				name := l.LineLabel
				if name == "" {
					name = l.Operator
				}
				if name == "" {
					name = l.DeviceName
				}
				s.Lines = append(s.Lines, fleetLine{l.ID, name, l.State, l.Capabilities.Dial, l.Signal})
			}
		}
	}
	if msg {
		if threads, e := api.repository.MessageThreads(ctx, store.ThreadQuery{Limit: 30}); e == nil {
			s.Messages = []fleetText{}
			for _, t := range threads {
				s.Messages = append(s.Messages, fleetText{t.ContactName, t.Peer, t.LastContent, t.LastTimestamp})
			}
		}
	}
	if contacts {
		if rows, e := api.repository.Contacts(ctx, store.ContactQuery{Limit: 100}); e == nil {
			s.Contacts = []fleetText{}
			for _, c := range rows {
				for _, n := range c.Phones {
					if n.OriginalNumber != "" {
						s.Contacts = append(s.Contacts, fleetText{Name: c.DisplayName, Phone: n.OriginalNumber})
					}
				}
			}
		}
	}
	return s
}

// Only intentional HTTPS gateway connections. Resolve once and pin the
// dialled IP for this connection. Never follow redirects or send cookies.
func fleetURL(origin string) (*url.URL, error) {
	u, e := url.Parse(origin)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || (u.Path != "" && u.Path != "/") || strings.Contains(u.Host, "%") {
		return nil, errors.New("invalid gateway")
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && !ip.Unmap().IsGlobalUnicast() {
		return nil, errors.New("invalid address")
	}
	authority, err := outboundAuthority(u)
	if err != nil {
		return nil, err
	}
	return &url.URL{Scheme: "https", Host: authority}, nil
}
func fleetDial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, e := net.SplitHostPort(address)
	if e != nil {
		return nil, e
	}
	ips, e := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if e != nil {
		return nil, e
	}
	var dial net.Dialer
	for _, ip := range ips {
		ip = ip.Unmap()
		if !ip.IsGlobalUnicast() {
			continue
		}
		conn, err := dial.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
	}
	return nil, errors.New("cannot connect")
}
func fetchFleet(ctx context.Context, p fleetPeer, content string) (*fleetView, error) {
	base, e := fleetURL(p.URL)
	if e != nil {
		return nil, e
	}
	config := &tls.Config{MinVersion: tls.VersionTLS12}
	if p.CA != "" {
		config.RootCAs = x509.NewCertPool()
		if strings.Contains(p.CA, "PRIVATE KEY") || !config.RootCAs.AppendCertsFromPEM([]byte(p.CA)) {
			return nil, errors.New("invalid ca")
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	transport := &http.Transport{DialContext: fleetDial, TLSClientConfig: config, DisableKeepAlives: true, MaxResponseHeaderBytes: 32768}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, sharePath, nil)
	if err != nil {
		return nil, err
	}
	r.URL.Scheme, r.URL.Host, r.Host = base.Scheme, base.Host, base.Host
	r.Header.Set("Authorization", "NasHub "+p.Token)
	if content != "" {
		r.Header.Set("X-NasHub-Content", content)
	}
	// Never redirect a snapshot request carrying a peer secret.
	res, e := transport.RoundTrip(r)
	if e != nil {
		return nil, e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, errors.New("peer rejected")
	}
	snapshot, err := decodeFleet(io.LimitReader(res.Body, (1<<20)+1))
	if err != nil {
		return nil, err
	}
	if content != "requested" {
		snapshot.Messages = nil
	}
	if content == "" {
		snapshot.Contacts = nil
	}
	return snapshot, nil
}
func decodeFleet(r io.Reader) (*fleetView, error) {
	data, e := io.ReadAll(r)
	var s fleetView
	if e != nil || len(data) > 1<<20 || json.Unmarshal(data, &s) != nil || s.Version == "" || s.Lines == nil || len(s.Lines) > 256 || len(s.Messages) > 30 || len(s.Contacts) > 1000 {
		return nil, errors.New("bad snapshot")
	}
	return &s, nil
}
func fleetPull(ctx context.Context, peers []fleetPeer, content string) []fleetResult {
	results := make([]fleetResult, len(peers))
	var tasks sync.WaitGroup
	for i, p := range peers {
		tasks.Add(1)
		go func() {
			defer tasks.Done()
			snap, _ := fetchFleet(ctx, p, content)
			results[i] = fleetResult{p.ID, p.Name, p.URL, snap}
		}()
	}
	tasks.Wait()
	return results
}
func (api *API) fleetAdmin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	user, ok := auth.PrincipalFromContext(r.Context())
	if !ok || !user.IsAdmin() {
		writeError(w, 403, "admin_required", "请使用管理员登录", "")
		return
	}
	var in struct {
		Action   string    `json:"action"`
		ID       string    `json:"id"`
		Messages bool      `json:"messages"`
		Contacts bool      `json:"contacts"`
		Peer     fleetPeer `json:"peer"`
	}
	if !decodeJSONBodyWithLimit(w, r, &in, 32768) {
		return
	}
	h := &api.hub
	if in.Action == "add" {
		p := &in.Peer
		origin, e := fleetURL(strings.TrimSpace(p.URL))
		p.Name = strings.TrimSpace(p.Name)
		if e != nil || p.Name == "" || len(p.Name) > 100 || !strings.HasPrefix(p.Token, "nsh1_") || len(p.Token) > 128 || len(p.CA) > 16384 || strings.EqualFold(origin.Host, r.Host) {
			writeError(w, 400, "invalid_peer", "检查名称、地址和共享密钥", "")
			return
		}
		p.URL = origin.String()
		if _, e = fetchFleet(r.Context(), *p, ""); e != nil {
			writeError(w, 422, "peer_unavailable", "连接失败，请核对地址、共享密钥、证书和对端版本", "")
			return
		}
	}
	h.fleet.Lock()
	defer h.fleet.Unlock()
	b, e := api.fleetBook()
	if e != nil {
		writeError(w, 503, "unavailable", "加密存储不可用", "")
		return
	}
	if in.Action == "list" || in.Action == "read" || in.Action == "directory" {
		peers := b.Peers
		if in.Action == "read" {
			peers = nil
			for _, p := range b.Peers {
				if p.ID == in.ID {
					peers = []fleetPeer{p}
				}
			}
		}
		h.fleet.Unlock()
		content := map[string]string{"read": "requested", "directory": "contacts"}[in.Action]
		results := fleetPull(r.Context(), peers, content)
		if in.Action == "directory" {
			own := api.fleetSnapshot(r.Context(), false, true)
			results = append([]fleetResult{{ID: "local", Snapshot: &own}}, results...)
		}
		h.fleet.Lock()
		writeJSON(w, 200, map[string]any{"enabled": len(b.Digest) > 0, "messages": b.Messages, "contacts": b.Contacts, "peers": results})
		return
	}
	key := ""
	switch in.Action {
	case "issue":
		key = "nsh1_" + rand.Text()
		hash := sha256.Sum256([]byte(key))
		b.Digest = hash[:]
		b.Owner = user.UserID
		b.Messages = in.Messages
		b.Contacts = in.Contacts
	case "revoke":
		b.Digest = nil
		b.Owner = ""
		b.Messages = false
		b.Contacts = false
	case "add":
		if len(b.Peers) >= 12 {
			writeError(w, 400, "limit", "最多连接 12 个网关", "")
			return
		}
		for _, p := range b.Peers {
			if p.URL == in.Peer.URL {
				writeError(w, 409, "duplicate", "此网关已存在", "")
				return
			}
		}
		in.Peer.ID = rand.Text()
		b.Peers = append(b.Peers, in.Peer)
	case "remove":
		for i, p := range b.Peers {
			if p.ID == in.ID {
				b.Peers = append(b.Peers[:i], b.Peers[i+1:]...)
				break
			}
		}
	default:
		writeError(w, 400, "invalid_action", "未知操作", "")
		return
	}
	if e = api.saveFleet(b); e != nil {
		writeError(w, 503, "unavailable", "保存失败", "")
		return
	}
	writeJSON(w, 200, map[string]string{"key": key})
}
