package webpush

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/callevents"
	"github.com/human-agent65535/modemdeck/internal/messageevents"
	"github.com/human-agent65535/modemdeck/internal/platform/database"
	"github.com/human-agent65535/modemdeck/internal/secretbox"
	"github.com/human-agent65535/modemdeck/internal/store"
)

const testEndpoint = "https://fcm.googleapis.com/fcm/send/private-browser-address"

// pushService stands in for a browser vendor's service.
type pushService struct {
	mu       sync.Mutex
	status   int
	header   http.Header
	err      error
	requests []*http.Request
	bodies   [][]byte
}

func (service *pushService) RoundTrip(request *http.Request) (*http.Response, error) {
	service.mu.Lock()
	defer service.mu.Unlock()
	body, _ := io.ReadAll(request.Body)
	service.requests = append(service.requests, request)
	service.bodies = append(service.bodies, body)
	if service.err != nil {
		return nil, service.err
	}
	return &http.Response{
		StatusCode: service.status, Header: service.header, Request: request,
		Body: io.NopCloser(strings.NewReader("")),
	}, nil
}

func (service *pushService) count() int {
	service.mu.Lock()
	defer service.mu.Unlock()
	return len(service.requests)
}

type harness struct {
	execSQL    func(string, ...any) (sql.Result, error)
	t          *testing.T
	repository *store.Store
	secrets    *secretbox.Box
	service    *pushService
	runtime    *Runtime
	browser    browser
	messages   *messageevents.Buffer
	calls      *callevents.Buffer
	log        *bytes.Buffer
	now        time.Time
	allow      bool
	signInLife time.Duration
	revision   int64
	line       store.HardwareLine
	lineID     string
	member     string
	session    auth.SessionTokenDigest
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	ctx := context.Background()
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
	h := &harness{
		execSQL: db.Exec,
		t:       t, repository: repository, secrets: secrets, browser: newBrowser(t),
		service: &pushService{status: http.StatusCreated}, log: &bytes.Buffer{},
		messages: messageevents.NewBuffer(8), calls: callevents.NewBuffer(8),
		now: time.Now().UTC().Truncate(time.Second), allow: true,
		signInLife: 30 * 24 * time.Hour,
		line: store.HardwareLine{
			ID: "endpoint-web-push", EquipmentIdentifier: "990000000000388",
			ICCID: "8901000000000000388", IMSI: "440500000000388",
		},
	}
	h.runtime = h.newRuntime()
	result, err := repository.ApplyHardwareSnapshotWithResult(ctx, store.HardwareSnapshot{
		BootEpoch: "web-push", Revision: "line", ObservedAt: h.now, Lines: []store.HardwareLine{h.line},
	})
	if err != nil {
		t.Fatal(err)
	}
	h.lineID = result.LineIDsByEndpoint[h.line.ID]
	member, err := repository.CreateMember(ctx, store.CreateMemberInput{
		Username: "web-push-member", PasswordHash: "fixture-hash", LineIDs: []string{h.lineID},
	})
	if err != nil {
		t.Fatal(err)
	}
	h.member, h.revision = member.ID, member.Revision
	h.session = h.signIn(1)
	return h
}

func (h *harness) newRuntime() *Runtime {
	h.t.Helper()
	runtime, err := NewRuntime(context.Background(), h.repository, h.secrets, h.messages, h.calls, Options{
		Logger:           slog.New(slog.NewTextHandler(h.log, nil)),
		SessionExpiresAt: func(_, lastSeen time.Time) time.Time { return lastSeen.Add(h.signInLife) },
		MayNotify:        func(string, string, string) bool { return h.allow },
		Now:              func() time.Time { return h.now },
		Transport:        h.service,
	})
	if err != nil {
		h.t.Fatal(err)
	}
	return runtime
}

func (h *harness) signIn(id byte) auth.SessionTokenDigest {
	h.t.Helper()
	digest := auth.SessionTokenDigest{id, 1}
	created, err := h.repository.CreateUserSessionIfPasswordHash(context.Background(), "fixture-hash", auth.UserSessionRecord{
		SessionTokenDigest: digest, CSRFTokenDigest: auth.CSRFTokenDigest{id, 2},
		UserID: h.member, CreatedAt: h.now, LastSeenAt: h.now,
	})
	if err != nil || !created {
		h.t.Fatalf("sign in = %t, %v", created, err)
	}
	return digest
}

func (h *harness) subscription() store.WebPushSubscription {
	return store.WebPushSubscription{
		SessionDigest: h.session, Endpoint: testEndpoint, P256DH: h.browser.p256dh(),
		AuthSecret: h.browser.auth(), ShowContent: true, Language: "zh", TimeZone: "Asia/Shanghai",
	}
}

func (h *harness) subscribe(change func(*store.WebPushSubscription)) {
	h.t.Helper()
	subscription := h.subscription()
	if change != nil {
		change(&subscription)
	}
	if err := h.runtime.Subscribe(context.Background(), subscription); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) receive(id string) store.Message {
	h.t.Helper()
	message, created, err := h.repository.UpsertHardwareMessage(context.Background(), store.HardwareMessage{
		LineID: h.line.ID, EndpointMessageID: id, Number: "+12025550106", Text: "验证码 314159",
		Direction: "incoming", State: "received", Timestamp: h.now, ObservedAt: h.now,
	})
	if err != nil || !created {
		h.t.Fatalf("receive = %t, %v", created, err)
	}
	return message
}

func (h *harness) pending() []store.WebPushDelivery {
	h.t.Helper()
	pending, err := h.repository.PendingWebPushDeliveries(context.Background(), h.now.Add(48*time.Hour), 100)
	if err != nil {
		h.t.Fatal(err)
	}
	return pending
}

func (h *harness) shown(index int) notification {
	h.t.Helper()
	plaintext, err := h.browser.decrypt(h.service.bodies[index])
	if err != nil {
		h.t.Fatal(err)
	}
	var result notification
	if err := json.Unmarshal(plaintext, &result); err != nil {
		h.t.Fatal(err)
	}
	return result
}

func TestMessageReachesTheBrowserOnceAndEncrypted(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.subscribe(nil)
	message := h.receive("one")
	h.runtime.drain(context.Background())
	h.runtime.drain(context.Background())
	if h.service.count() != 1 {
		t.Fatalf("requests = %d", h.service.count())
	}
	request := h.service.requests[0]
	if request.URL.String() != testEndpoint || request.Header.Get("Content-Encoding") != "aes128gcm" ||
		request.Header.Get("TTL") != "86400" || request.Header.Get("Urgency") != "high" ||
		!strings.HasSuffix(request.Header.Get("Authorization"), "k="+h.runtime.PublicKey()) {
		t.Fatalf("request = %s %v", request.URL, request.Header)
	}
	if bytes.Contains(h.service.bodies[0], []byte("314159")) {
		t.Fatal("the push service can read the message")
	}
	got := h.shown(0)
	if got.Kind != "sms" || got.From != "+12025550106" || got.Body != "验证码 314159" || got.Silent ||
		got.ID != fmt.Sprint(message.ID) || got.Tag != "modemdeck-sms-"+got.ID || got.Language != "zh" {
		t.Fatalf("notification = %+v", got)
	}
}

// The same pair is asserted in web/runtime-tests/webPush.test.ts.
func TestThreadReferenceMatchesTheWebClient(t *testing.T) {
	t.Parallel()
	if got := threadReference("line_fixture", "+12025550106"); got != "a198f82f29685e53" {
		t.Fatalf("reference = %s", got)
	}
}

func TestHiddenContentNeverLeavesTheGateway(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.subscribe(func(s *store.WebPushSubscription) { s.ShowContent = false })
	h.receive("hidden")
	h.runtime.drain(context.Background())
	if got := h.shown(0); got.From != "" || got.Body != "" || got.Line != "" || got.ID == "" {
		t.Fatalf("notification = %+v", got)
	}
}

func TestMissedCallIsNotified(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.subscribe(nil)
	call := store.HardwareCall{
		AppID: "missed-1", LineID: h.lineID, EndpointLineID: h.line.ID, EndpointCallID: "endpoint-missed-1",
		Number: "+12025550107", Direction: "incoming", Phase: "ringing", ObservedAt: h.now,
	}
	for _, phase := range []string{"ringing", "ended"} {
		call.Phase = phase
		if _, err := h.repository.ApplyHardwareSnapshotWithResult(context.Background(), store.HardwareSnapshot{
			BootEpoch: "web-push", Revision: phase, ObservedAt: h.now,
			Lines: []store.HardwareLine{h.line}, Calls: []store.HardwareCall{call},
		}); err != nil {
			t.Fatal(err)
		}
	}
	h.runtime.drain(context.Background())
	if h.service.count() != 1 {
		t.Fatalf("requests = %d", h.service.count())
	}
	if got := h.shown(0); got.Kind != "missed" || got.From != "+12025550107" || got.ID != "missed-1" {
		t.Fatalf("notification = %+v", got)
	}
}

// Every reason a message must not be shown any more, checked when it is sent.
func TestDeliveryIsCheckedAgainBeforeSending(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, change := range map[string]func(*harness, store.Message){
		"line access removed": func(h *harness, _ store.Message) {
			if _, err := h.repository.UpdateMember(ctx, h.member, store.UpdateMemberInput{
				Username: "web-push-member", Enabled: true, Revision: h.revision,
			}); err != nil {
				h.t.Fatal(err)
			}
		},
		"forwarding policy": func(h *harness, _ store.Message) { h.allow = false },
		"sign-in expired":   func(h *harness, _ store.Message) { h.signInLife = 0 },
		"message read": func(h *harness, message store.Message) {
			reader := auth.ContextWithPrincipal(ctx, auth.Principal{
				UserID: h.member, Role: auth.RoleMember, AllowedLineIDs: []string{h.lineID},
			})
			if err := h.repository.MarkMessageThreadReadByLine(reader, message.LineID, message.Peer); err != nil {
				h.t.Fatal(err)
			}
		},
		"signed out": func(h *harness, _ store.Message) {
			if err := h.repository.DeleteSessionByTokenDigest(ctx, h.session); err != nil {
				h.t.Fatal(err)
			}
		},
		"turned off": func(h *harness, _ store.Message) {
			if err := h.runtime.Unsubscribe(ctx, h.session); err != nil {
				h.t.Fatal(err)
			}
		},
		"a day has passed": func(h *harness, _ store.Message) { h.now = h.now.Add(24 * time.Hour) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			h.subscribe(nil)
			change(h, h.receive("checked"))
			h.runtime.drain(ctx)
			if h.service.count() != 0 || len(h.pending()) != 0 {
				t.Fatalf("requests = %d, pending = %d", h.service.count(), len(h.pending()))
			}
		})
	}
}

func TestOutageIsRetriedAndNeverLogsTheBrowserAddress(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.subscribe(nil)
	h.receive("outage")
	h.service.err = errors.New("dial tcp: " + testEndpoint)
	h.runtime.drain(context.Background())
	pending := h.pending()
	if len(pending) != 1 || pending[0].AttemptCount != 1 {
		t.Fatalf("pending = %+v", pending)
	}
	h.runtime.drain(context.Background())
	if h.service.count() != 1 {
		t.Fatal("retried without waiting")
	}
	if output := h.log.String(); output == "" || strings.Contains(output, "private-browser-address") ||
		strings.Contains(output, "314159") || strings.Contains(output, "2025550106") {
		t.Fatalf("log = %s", output)
	}
	h.service.err = nil
	h.now = h.now.Add(time.Minute)
	h.runtime.drain(context.Background())
	if h.service.count() != 2 || len(h.pending()) != 0 {
		t.Fatalf("requests = %d, pending = %d", h.service.count(), len(h.pending()))
	}
}

func TestPermanentOutageStops(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.subscribe(nil)
	h.receive("blocked")
	h.service.status = http.StatusServiceUnavailable
	for range 40 {
		h.runtime.drain(context.Background())
		h.now = h.now.Add(time.Hour)
	}
	if count := h.service.count(); count != len(retryDelays)+1 || len(h.pending()) != 0 {
		t.Fatalf("requests = %d, pending = %d", count, len(h.pending()))
	}
}

func TestRetryAfterIsHonoured(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.subscribe(nil)
	h.receive("busy")
	h.service.status, h.service.header = http.StatusTooManyRequests, http.Header{"Retry-After": {"600"}}
	h.runtime.drain(context.Background())
	next, found, err := h.repository.NextWebPushAttempt(context.Background())
	if err != nil || !found || next.Sub(h.now) != 10*time.Minute {
		t.Fatalf("next = %v, %t, %v", next.Sub(h.now), found, err)
	}
}

func TestGoneSubscriptionIsForgotten(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.subscribe(nil)
	h.receive("gone")
	h.service.status = http.StatusGone
	h.runtime.drain(context.Background())
	if _, found, err := h.runtime.Subscription(context.Background(), h.session); err != nil || found {
		t.Fatalf("subscription kept = %t, %v", found, err)
	}
}

func TestInterruptedDeliveryIsRepeatedAfterRestart(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.subscribe(nil)
	h.receive("interrupted")
	delivery := h.pending()[0]
	if claimed, err := h.repository.ClaimWebPushDelivery(
		context.Background(), delivery.EventKey, delivery.Subscription.ID, "lost",
	); err != nil || !claimed {
		t.Fatalf("claim = %t, %v", claimed, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); h.runtime.Run(ctx) }()
	deadline := time.Now().Add(5 * time.Second)
	for h.service.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
	if h.service.count() != 1 {
		t.Fatalf("requests = %d", h.service.count())
	}
}

// Signing in as somebody else on the same browser must end the first
// account's notifications there.
func TestBrowserBelongsToWhoeverIsSignedIn(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.subscribe(nil)
	first := h.session
	h.session = h.signIn(9)
	h.subscribe(nil)
	if _, found, err := h.runtime.Subscription(context.Background(), first); err != nil || found {
		t.Fatalf("first session still subscribed = %t, %v", found, err)
	}
	h.receive("one")
	h.runtime.drain(context.Background())
	if h.service.count() != 1 {
		t.Fatalf("requests = %d", h.service.count())
	}
	ended := h.subscription()
	ended.SessionDigest = auth.SessionTokenDigest{42}
	if err := h.runtime.Subscribe(context.Background(), ended); !errors.Is(err, store.ErrWebPushSessionEnded) {
		t.Fatalf("unknown session error = %v", err)
	}
}

func TestSubscribeRefusesUnusableInput(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	for name, change := range map[string]func(*store.WebPushSubscription){
		"private address": func(s *store.WebPushSubscription) { s.Endpoint = "https://192.168.1.1/admin" },
		"bad key":         func(s *store.WebPushSubscription) { s.P256DH = "AAAA" },
		"bad secret":      func(s *store.WebPushSubscription) { s.AuthSecret = "AAAA" },
		"bad hours":       func(s *store.WebPushSubscription) { s.QuietTo = 24 },
	} {
		subscription := h.subscription()
		change(&subscription)
		if err := h.runtime.Subscribe(context.Background(), subscription); !errors.Is(err, ErrInvalidSubscription) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestIdentitySurvivesRestartAndIsReplacedWithAnotherKey(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.subscribe(nil)
	public := h.runtime.PublicKey()
	if again := h.newRuntime().PublicKey(); again != public {
		t.Fatal("identity changed across a restart")
	}
	h.secrets, _ = secretbox.New(bytes.Repeat([]byte{8}, secretbox.KeySize))
	replaced := h.newRuntime()
	if replaced.PublicKey() == public {
		t.Fatal("identity opened with the wrong key")
	}
	if _, found, _ := replaced.Subscription(context.Background(), h.session); found {
		t.Fatal("a subscription outlived the key it was bound to")
	}
}

func TestSendTestReportsWhatHappened(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	ctx := context.Background()
	if _, err := h.runtime.SendTest(ctx, h.session); !errors.Is(err, ErrNotSubscribed) {
		t.Fatalf("error = %v", err)
	}
	h.subscribe(nil)
	for _, step := range []struct {
		status int
		err    error
		want   string
	}{
		{status: 201, want: "accepted"},
		{status: 503, want: "unreachable"},
		{err: errors.New("i/o timeout"), want: "unreachable"},
		{status: 403, want: "rejected"},
		{status: 410, want: "gone"},
	} {
		h.now = h.now.Add(testInterval)
		h.service.status, h.service.err = step.status, step.err
		if got, err := h.runtime.SendTest(ctx, h.session); err != nil || got != step.want {
			t.Fatalf("%d: %q, %v; want %q", step.status, got, err, step.want)
		}
		if step.want == "accepted" {
			if _, err := h.runtime.SendTest(ctx, h.session); !errors.Is(err, ErrTestTooSoon) {
				t.Fatalf("immediate repeat = %v", err)
			}
		}
	}
}

func TestQuietHoursFollowTheBrowserClock(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 25, 16, 0, 0, 0, time.UTC) // midnight in Shanghai
	subscription := store.WebPushSubscription{QuietFrom: 23, QuietTo: 7, TimeZone: "Asia/Shanghai"}
	if !quiet(subscription, at) || quiet(subscription, at.Add(7*time.Hour)) || !quiet(subscription, at.Add(6*time.Hour)) {
		t.Fatal("overnight hours are wrong")
	}
	subscription.QuietFrom, subscription.QuietTo = 0, 1
	if !quiet(subscription, at) || quiet(subscription, at.Add(time.Hour)) {
		t.Fatal("daytime hours are wrong")
	}
	subscription.QuietTo = 0
	if quiet(subscription, at) {
		t.Fatal("equal hours must mean no quiet time")
	}
}

func TestMessagesFromAnotherNASReachAdministratorsOnly(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.subscribe(nil)
	message := store.DirectMessage{
		MessageID: "m1", PeerName: "Office", Kind: store.NotificationIncomingSMS, LineLabel: "Main",
		Sender: "+12025550106", Body: "remote text", OccurredAt: h.now,
	}
	h.runtime.AnnounceRemote(t.Context(), message)
	if h.service.count() != 0 {
		t.Fatal("a member was told about another NAS")
	}
	if created, err := h.repository.CreateAdminIfAbsent(t.Context(), auth.AdminCredentials{
		Username: "web-push-admin", PasswordHash: "fixture-hash",
	}); err != nil || !created {
		t.Fatalf("administrator = %t, %v", created, err)
	}
	h.member = "user_admin"
	h.session = h.signIn(2)
	h.subscribe(nil)
	h.runtime.AnnounceRemote(t.Context(), message)
	if h.service.count() != 1 {
		t.Fatalf("requests = %d", h.service.count())
	}
	if got := h.shown(0); !got.Remote || got.From != message.Sender || got.Line != "Office Main" || got.Body != "remote text" {
		t.Fatalf("notification = %+v", got)
	}
	h.subscribe(func(s *store.WebPushSubscription) { s.ShowContent = false })
	h.runtime.AnnounceRemote(t.Context(), message)
	if got := h.shown(1); got.From != "" || got.Line != "" || got.Body != "" {
		t.Fatalf("hidden content was sent: %+v", got)
	}
	h.now = h.now.Add(h.signInLife + time.Hour)
	h.runtime.AnnounceRemote(t.Context(), message)
	if h.service.count() != 2 {
		t.Fatal("an expired sign-in was notified")
	}
}
