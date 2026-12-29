// SPDX-License-Identifier: AGPL-3.0-only
package direct

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/btlite/dhttest"
	"github.com/human-agent65535/modemdeck/internal/callevents"
	"github.com/human-agent65535/modemdeck/internal/messageevents"
	"github.com/human-agent65535/modemdeck/internal/platform/database"
	"github.com/human-agent65535/modemdeck/internal/secretbox"
	"github.com/human-agent65535/modemdeck/internal/store"
)

var quick = timing{
	fast: 2 * time.Second, slow: 4 * time.Second, fastTries: 50, lead: 700 * time.Millisecond,
	punch: 1500 * time.Millisecond, prepare: 200 * time.Millisecond, interval: 50 * time.Millisecond,
	settle: 100 * time.Millisecond, republish: time.Minute, pairPoll: 50 * time.Millisecond,
}

type loopback struct {
	net.PacketConn
	info SocketInfo
}

func (l *loopback) Info() SocketInfo                        { return l.info }
func (l *loopback) WriteNear([]byte, net.Addr, uint8) error { return nil }

func listen(host string) func(context.Context, uint16) (Socket, error) {
	return func(context.Context, uint16) (Socket, error) {
		conn, err := net.ListenPacket("udp4", host+":0")
		if err != nil {
			return nil, err
		}
		address := conn.LocalAddr().(*net.UDPAddr).AddrPort()
		return &loopback{conn, SocketInfo{Port4: address.Port(), IPv4: address.Addr()}}, nil
	}
}

// post is an NKN stand-in: addresses are names, delivery is asynchronous.
type post struct {
	mu    sync.Mutex
	boxes map[string]*Runtime
	down  bool
	seen  [][]byte
}

type postbox struct {
	post *post
	name string
}

func (b postbox) Address() string { return b.name }
func (b postbox) Send(_ context.Context, to string, data []byte) error {
	b.post.mu.Lock()
	defer b.post.mu.Unlock()
	if b.post.down {
		return errors.New("NKN is down")
	}
	b.post.seen = append(b.post.seen, data)
	if target := b.post.boxes[to]; target != nil {
		go target.ReceiveRelay(b.name, data)
	}
	return nil
}

type nas struct {
	t          *testing.T
	runtime    *Runtime
	repository *store.Store
	secrets    *secretbox.Box
	messages   *messageevents.Buffer
	line       store.HardwareLine
	lineID     string
	received   chan store.DirectMessage
	deny       atomic.Bool
}

func newNAS(t *testing.T, name string, bootstrap []string, relay *post, open func(context.Context, uint16) (Socket, error)) *nas {
	t.Helper()
	ctx := t.Context()
	db, err := database.Open(ctx, database.Config{TargetPath: filepath.Join(t.TempDir(), "modemdeck.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repository, err := store.New(db)
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := secretbox.New(bytes.Repeat([]byte{7}, secretbox.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	n := &nas{
		t: t, repository: repository, secrets: secrets, messages: messageevents.NewBuffer(8),
		received: make(chan store.DirectMessage, 32),
		line: store.HardwareLine{
			ID: "endpoint-direct", EquipmentIdentifier: "990000000000388",
			ICCID: "8901000000000000388", IMSI: "440500000000388",
		},
	}
	result, err := repository.ApplyHardwareSnapshotWithResult(ctx, store.HardwareSnapshot{
		BootEpoch: "direct", Revision: "line", ObservedAt: time.Now(), Lines: []store.HardwareLine{n.line},
	})
	if err != nil {
		t.Fatal(err)
	}
	n.lineID = result.LineIDsByEndpoint[n.line.ID]
	n.runtime, err = NewRuntime(ctx, repository, secrets, n.messages, callevents.NewBuffer(8), Options{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Name: name, Open: open,
		MayNotify: func(string, string, string) bool { return !n.deny.Load() },
		Received:  func(m store.DirectMessage) { n.received <- m },
	})
	if err != nil {
		t.Fatal(err)
	}
	n.runtime.timing, n.runtime.bootstrap, n.runtime.local = quick, bootstrap, true
	if relay != nil {
		relay.mu.Lock()
		relay.boxes[name] = n.runtime
		relay.mu.Unlock()
		n.runtime.SetRelay(postbox{relay, name})
	}
	running, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); n.runtime.Run(running) }()
	t.Cleanup(func() { stop(); <-done })
	return n
}

func (n *nas) status() Status {
	n.t.Helper()
	status, err := n.runtime.Status(context.Background())
	if err != nil {
		n.t.Fatal(err)
	}
	return status
}

func eventually(t *testing.T, what string, check func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if check() {
			return
		}
	}
	t.Fatalf("never happened: %s", what)
}

func (n *nas) peer(other *nas) *PeerStatus {
	for _, p := range n.status().Peers {
		if p.ID == other.runtime.identity.id {
			return &p
		}
	}
	return nil
}

func pair(t *testing.T, a, b *nas) {
	t.Helper()
	if err := a.runtime.StartPairing(""); err != nil {
		t.Fatal(err)
	}
	if err := b.runtime.StartPairing(strings.ToLower(a.status().Pairing.Code)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "both sides store the pairing", func() bool { return a.peer(b) != nil && b.peer(a) != nil })
}

func (n *nas) connected(other *nas) bool {
	p := n.peer(other)
	return p != nil && p.State == StateConnected
}

func (n *nas) share(with *nas) {
	n.t.Helper()
	if err := n.runtime.SavePeer(context.Background(), store.DirectPeer{
		ID: with.runtime.identity.id, Name: "peer", ShareSMS: true, ShareCalls: true, LineIDs: []string{n.lineID},
	}); err != nil {
		n.t.Fatal(err)
	}
}

func (n *nas) sms(id, text string) {
	n.t.Helper()
	now := time.Now()
	if _, created, err := n.repository.UpsertHardwareMessage(context.Background(), store.HardwareMessage{
		LineID: n.line.ID, EndpointMessageID: id, Number: "+12025550106", Text: text,
		Direction: "incoming", State: "received", Timestamp: now, ObservedAt: now,
	}); err != nil || !created {
		n.t.Fatalf("receive = %t, %v", created, err)
	}
	nudge(n.runtime.wake)
}

func (n *nas) expect(text string) store.DirectMessage {
	n.t.Helper()
	select {
	case m := <-n.received:
		if m.Body != text {
			n.t.Fatalf("received %q, want %q", m.Body, text)
		}
		return m
	case <-time.After(20 * time.Second):
		n.t.Fatalf("%q never arrived: %+v", text, n.status())
	}
	return store.DirectMessage{}
}

func TestTwoNASPairConnectAndShareMessages(t *testing.T) {
	t.Parallel()
	dht, bootstrap := dhttest.Start(t)
	home, office := newNAS(t, "家里", bootstrap, nil, listen("127.0.0.1")), newNAS(t, "办公室", bootstrap, nil, listen("127.0.0.1"))
	pair(t, home, office)
	if got := office.peer(home); got.Name != "家里" || got.CheckCode != home.peer(office).CheckCode || len(got.CheckCode) != 6 {
		t.Fatalf("peer = %+v", got)
	}
	home.sms("private", "未共享")
	eventually(t, "a direct connection on both sides", func() bool { return home.connected(office) && office.connected(home) })

	home.share(office)
	home.sms("first", "你好")
	message := office.expect("你好")
	eventually(t, "direct response sampled", func() bool {
		s := home.peer(office).Route
		return s != nil && s.Path != "nkn" && s.Path != "peer" && s.RoundTrip != nil
	})
	if message.Sender != "+12025550106" || message.PeerName != "家里" || message.Kind != store.NotificationIncomingSMS {
		t.Fatalf("message = %+v", message)
	}
	// The same message again, as after a lost answer.
	added, err := office.repository.SaveDirectMessage(context.Background(), message)
	if err != nil || added {
		t.Fatalf("a repeated message was stored again: %t, %v", added, err)
	}

	home.deny.Store(true)
	home.sms("blocked", "验证码 314159")
	eventually(t, "the policy decides", func() bool { return home.peer(office).Waiting == 0 })
	home.deny.Store(false)
	home.sms("after", "第二条")
	office.expect("第二条")

	for _, value := range dht.Values() {
		for _, secret := range []string{"127.0.0", "家里", "你好", "\"c\":", serverName} {
			if strings.Contains(value, secret) {
				t.Fatalf("the DHT can read %q", secret)
			}
		}
	}
}

func TestMessagesWaitForTheOtherNASAndSurviveItsRestart(t *testing.T) {
	t.Parallel()
	_, bootstrap := dhttest.Start(t)
	var sockets sync.Map
	open := func(ctx context.Context, port uint16) (Socket, error) {
		if _, blocked := sockets.Load("blocked"); blocked {
			return nil, errors.New("agent is away")
		}
		socket, err := listen("127.0.0.1")(ctx, port)
		sockets.Store("socket", socket)
		return socket, err
	}
	home, office := newNAS(t, "home", bootstrap, nil, listen("127.0.0.1")), newNAS(t, "office", bootstrap, nil, open)
	pair(t, home, office)
	home.share(office)
	eventually(t, "connected", func() bool { return home.connected(office) })

	sockets.Store("blocked", true)
	socket, _ := sockets.Load("socket")
	_ = socket.(Socket).Close()
	eventually(t, "the outage is reported", func() bool { return office.status().Error != "" && !office.connected(home) })
	// The hub learns of it only by silence, so end its side here.
	_ = home.runtime.connection(office.runtime.identity.id).CloseWithError(0, "test")
	home.sms("offline", "等一下")
	eventually(t, "the message waits", func() bool { return home.peer(office).Waiting == 1 })
	sockets.Delete("blocked")
	office.runtime.changed()
	office.expect("等一下")
	eventually(t, "nothing is left", func() bool { return home.peer(office).Waiting == 0 })
}

func TestRouteChangesRestoreDirectAfterRelay(t *testing.T) {
	r := &Runtime{present: map[string]*presence{}}
	record := func(path string) *RouteSample {
		start := time.Now().Add(-time.Millisecond)
		if path == "unreachable" {
			start = time.Time{}
		}
		r.routeResult("other", path, start)
		return r.present["other"].route
	}
	if s := record("unreachable"); s.RoundTrip != nil || s.Reason != "waiting" {
		t.Fatal(s)
	}
	if s := record("nkn"); s.RoundTrip == nil || s.Reason != "direct_unavailable" {
		t.Fatal(s)
	}
	sw := record("lan")
	if sw.Reason != "recovered" || !record("lan").Changed.Equal(sw.Changed) {
		t.Fatal("lost recovery event")
	}
}

func TestNKNCarriesSealedMessagesWhenNoDirectPathExists(t *testing.T) {
	t.Parallel()
	_, bootstrap := dhttest.Start(t)
	relay := &post{boxes: map[string]*Runtime{}}
	home, office := newNAS(t, "home", bootstrap, relay, listen("127.0.0.1")), newNAS(t, "office", bootstrap, relay, listen("127.0.0.1"))
	pair(t, home, office)
	// From here on neither has a port, as if everything but NKN were blocked.
	for _, n := range []*nas{home, office} {
		n.runtime.mu.Lock()
		e := n.runtime.endpoint
		n.runtime.mu.Unlock()
		n.runtime.open = func(context.Context, uint16) (Socket, error) { return nil, errors.New("blocked") }
		e.cancel()
		eventually(t, "the port is gone", func() bool { return !n.status().Running })
	}
	home.share(office)
	if err := home.runtime.Probe(t.Context(), office.runtime.identity.id); err != nil {
		t.Fatal(err)
	}
	if err := home.runtime.Probe(t.Context(), office.runtime.identity.id); !errors.Is(err, ErrProbeBusy) {
		t.Fatal("unbounded probes")
	}
	if err := home.runtime.Probe(t.Context(), "other"); !errors.Is(err, ErrInvalid) {
		t.Fatal("unpaired probe")
	}
	home.sms("relayed", "绕路")
	office.expect("绕路")
	// The answer may still be on its way back.
	eventually(t, "the other way is shown", func() bool { return home.peer(office).Relayed })
	eventually(t, "NKN reply sampled", func() bool {
		s := home.peer(office).Route
		return s != nil && s.Path == "nkn" && s.Reason == "direct_unavailable" && s.RoundTrip != nil
	})
	if got := home.peer(office); got.State == StateConnected {
		t.Fatalf("status claims a direct connection: %+v", got)
	}
	relay.mu.Lock()
	defer relay.mu.Unlock()
	for _, data := range relay.seen {
		if bytes.Contains(data, []byte("绕路")) || bytes.Contains(data, []byte("2025550106")) {
			t.Fatal("NKN can read the message")
		}
	}
}

func TestCommonNASPassesMessagesOnlyWhenAllowed(t *testing.T) {
	t.Parallel()
	_, bootstrap := dhttest.Start(t)
	home, office, cloud := newNAS(t, "home", bootstrap, nil, listen("127.0.0.1")),
		newNAS(t, "office", bootstrap, nil, listen("127.0.0.1")), newNAS(t, "cloud", bootstrap, nil, listen("127.0.0.1"))
	pair(t, home, office)
	pair(t, home, cloud)
	pair(t, office, cloud)
	eventually(t, "both reach the common NAS", func() bool { return cloud.connected(home) && cloud.connected(office) })
	home.share(office)
	id := office.runtime.identity.id
	link := home.runtime.active().link(id)
	send := func() (answer, error) {
		return home.runtime.sendRelayed(context.Background(), id, message{Kind: kindEvent, Event: &event{
			ID: "relayed", Kind: store.NotificationIncomingSMS, Body: "借道", At: time.Now().Unix(),
		}})
	}
	if link == nil {
		t.Fatal("no link")
	}
	if _, err := send(); err == nil {
		t.Fatal("passed on without permission")
	}
	if err := cloud.runtime.Configure(context.Background(), Settings{Enabled: true, Name: "cloud", ListenPort: DefaultPort, Relay: true}); err != nil {
		t.Fatal(err)
	}
	if result, err := send(); err != nil || !result.OK {
		t.Fatalf("relay = %+v, %v", result, err)
	}
	office.expect("借道")
	if messages, _, _ := cloud.repository.DirectMessages(context.Background(), 10); len(messages) != 0 {
		t.Fatal("the common NAS kept the message")
	}
}

func TestUnpairingEndsBothSides(t *testing.T) {
	t.Parallel()
	_, bootstrap := dhttest.Start(t)
	home, office := newNAS(t, "home", bootstrap, nil, listen("127.0.0.1")), newNAS(t, "office", bootstrap, nil, listen("127.0.0.1"))
	pair(t, home, office)
	eventually(t, "connected", func() bool { return home.connected(office) && office.connected(home) })
	if err := home.runtime.RemovePeer(context.Background(), office.runtime.identity.id); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the other side knows", func() bool { p := office.peer(home); return p != nil && p.Ended && p.State == StateOff })
	eventually(t, "no port stays open", func() bool { return !home.status().Running && !office.status().Running })
	pair(t, office, home)
	eventually(t, "connected again", func() bool { return home.connected(office) && !office.peer(home).Ended })
}

func TestPairingFailsHonestly(t *testing.T) {
	t.Parallel()
	_, bootstrap := dhttest.Start(t)
	n := newNAS(t, "home", bootstrap, nil, listen("127.0.0.1"))
	if err := n.runtime.StartPairing("WRONG"); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("wrong code: %v", err)
	}
	if err := n.runtime.StartPairing(""); err != nil {
		t.Fatal(err)
	}
	if status := n.status(); status.Pairing.State != PairingWaiting || len(status.Peers) != 0 {
		t.Fatalf("status = %+v", status)
	}
	// A code used once is worthless to whoever sees it later.
	first, late := newNAS(t, "first", bootstrap, nil, listen("127.0.0.1")), newNAS(t, "late", bootstrap, nil, listen("127.0.0.1"))
	code := n.status().Pairing.Code
	if err := first.runtime.StartPairing(code); err != nil {
		t.Fatal(err)
	}
	eventually(t, "paired", func() bool { return n.peer(first) != nil && first.peer(n) != nil })
	if err := late.runtime.StartPairing(code); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	if len(late.status().Peers) != 0 || n.peer(late) != nil {
		t.Fatal("a used code paired again")
	}

	alone := newNAS(t, "alone", []string{"127.0.0.1:9"}, nil, listen("127.0.0.1"))
	if err := alone.runtime.StartPairing(""); err != nil {
		t.Fatal(err)
	}
	eventually(t, "a missing DHT is reported", func() bool { return alone.status().Pairing.Reason == PairingNoDHT })
	broken := newNAS(t, "broken", bootstrap, nil, nil)
	_ = broken.runtime.StartPairing("")
	eventually(t, "a missing port is reported", func() bool { return broken.status().Pairing.Reason == PairingOffline })
}

func TestStrangersGetNoAnswerFromThePort(t *testing.T) {
	t.Parallel()
	_, bootstrap := dhttest.Start(t)
	home, office := newNAS(t, "home", bootstrap, nil, listen("127.0.0.1")), newNAS(t, "office", bootstrap, nil, listen("127.0.0.1"))
	pair(t, home, office)
	eventually(t, "connected", func() bool { return home.connected(office) })
	stranger, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer stranger.Close()
	port := home.runtime.active().socket.Info().Port4
	to := net.UDPAddrFromAddrPort(netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), port))
	probe := append([]byte{0xc0, 0x1a, 0x2a, 0x3a, 0x4a, 8}, bytes.Repeat([]byte{1}, 1250)...) // unknown QUIC version
	secret := derive([]byte("other"), "x", 32)
	for _, data := range [][]byte{probe, newChannel(secret, "a", "b").ping(pingKind, 1), {0xff}, []byte("d1:q4:ping1:t2:aa1:y1:qe")} {
		if _, err := stranger.WriteTo(data, to); err != nil {
			t.Fatal(err)
		}
	}
	_ = stranger.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	if n, _, err := stranger.ReadFrom(make([]byte, 2048)); err == nil {
		t.Fatalf("answered a stranger with %d bytes", n)
	}
}

func TestIdentitySurvivesRestartButNotAnotherKey(t *testing.T) {
	t.Parallel()
	_, bootstrap := dhttest.Start(t)
	n := newNAS(t, "home", bootstrap, nil, nil)
	again := func(key byte) string {
		secrets, _ := secretbox.New(bytes.Repeat([]byte{key}, secretbox.KeySize))
		r, err := NewRuntime(t.Context(), n.repository, secrets, n.messages, callevents.NewBuffer(1), Options{
			MayNotify: func(string, string, string) bool { return true }, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		})
		if err != nil {
			t.Fatal(err)
		}
		return r.identity.id
	}
	if again(7) != n.runtime.identity.id {
		t.Fatal("the identity changed")
	}
	if again(8) == n.runtime.identity.id {
		t.Fatal("an unreadable identity was kept")
	}
}

func TestPairingRecordFitsTheDHT(t *testing.T) {
	encoded, err := newIdentity()
	if err != nil {
		t.Fatal(err)
	}
	i, err := parseIdentity(encoded)
	if err != nil {
		t.Fatal(err)
	}
	c := contact{
		Certificate: i.certificateBytes(), Exchange: i.exchange.PublicKey().Bytes(),
		Name: cleanName(strings.Repeat("名", 100)), NKN: strings.Repeat("a", maxNKNAddress), Seen: i.id,
	}
	if err := c.validate(); err != nil {
		t.Fatal(err)
	}
	_, secret := newCode()
	item, err := newChannel(secret, "creator", "guest").item(c, 0, 1)
	if err != nil || !item.Verify() {
		t.Fatalf("record of %d bytes does not fit: %v", len(item.Value), err)
	}
	var read contact
	if newChannel(secret, "guest", "creator").read(item, &read) != nil || read.id() != i.id {
		t.Fatal("the other side cannot read it")
	}
	if newChannel(secret, "creator", "guest").read(item, &read) == nil {
		t.Fatal("a side accepts its own record")
	}
}

func TestPlacesChangeDailyAndOverlapAtMidnight(t *testing.T) {
	c := newChannel([]byte("secret"), "a", "b")
	key, salt := c.place("a", 1)
	next, nextSalt := c.place("a", 2)
	if key.Equal(next) || salt == nextSalt {
		t.Fatal("the place does not change")
	}
	midnight := time.Unix(86400*20000, 0)
	for _, at := range []time.Duration{-30 * time.Minute, 30 * time.Minute} {
		if got := periods(midnight.Add(at)); len(got) != 2 {
			t.Fatalf("periods = %v", got)
		}
	}
	if got := periods(midnight.Add(12 * time.Hour)); fmt.Sprint(got) != "[20000]" {
		t.Fatalf("periods = %v", got)
	}
}
