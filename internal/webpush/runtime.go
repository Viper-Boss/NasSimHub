package webpush

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // quiet hours follow the browser's zone; the image has no zone files
	"unicode/utf8"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/callevents"
	"github.com/human-agent65535/modemdeck/internal/messageevents"
	"github.com/human-agent65535/modemdeck/internal/outbox"
	"github.com/human-agent65535/modemdeck/internal/secretbox"
	"github.com/human-agent65535/modemdeck/internal/store"
)

const (
	deliveryTimeout   = 12 * time.Second
	sweepInterval     = 30 * time.Second
	batchSize         = 100
	parallelSends     = 6
	maximumBodyRunes  = 240
	maximumTitleRunes = 80
	testInterval      = 5 * time.Second
)

var (
	identityAssociatedData = []byte("nassimhub-web-push-identity-v1")

	retryDelays = [...]time.Duration{
		5 * time.Second, 30 * time.Second, 2 * time.Minute, 10 * time.Minute,
		30 * time.Minute, time.Hour, 3 * time.Hour, 6 * time.Hour,
	}

	ErrNotSubscribed = errors.New("this browser has no push subscription")
	ErrTestTooSoon   = errors.New("a test notification was sent a moment ago")
)

type Repository interface {
	QueueDueReminders(context.Context, time.Time) error
	ExpireVoiceNotes(context.Context, time.Time) error
	WebPushAudience(context.Context) ([]store.WebPushDelivery, error)
	WebPushIdentity(context.Context) (store.WebPushIdentity, bool, error)
	ReplaceWebPushIdentity(context.Context, store.WebPushIdentity) error
	WebPushSubscription(context.Context, auth.SessionTokenDigest) (store.WebPushSubscription, bool, error)
	SaveWebPushSubscription(context.Context, store.WebPushSubscription) error
	DeleteWebPushSubscription(context.Context, auth.SessionTokenDigest) error
	ForgetWebPushEndpoint(ctx context.Context, id, endpoint string) error
	PendingWebPushDeliveries(context.Context, time.Time, int) ([]store.WebPushDelivery, error)
	NextWebPushAttempt(context.Context) (time.Time, bool, error)
	RequeueSendingWebPushes(context.Context, time.Time) error
	ClaimWebPushDelivery(ctx context.Context, eventKey, subscriptionID, attemptToken string) (bool, error)
	ClaimedWebPushDelivery(context.Context, string, string, string) (store.WebPushDelivery, error)
	FinishWebPushDelivery(
		ctx context.Context,
		eventKey, subscriptionID, attemptToken, status, errorClass string,
		nextAttempt time.Time,
	) error
}

type Options struct {
	Logger *slog.Logger
	// SessionExpiresAt applies the sign-in limits: a browser that would have
	// to sign in again must not go on receiving messages.
	SessionExpiresAt func(createdAt, lastSeenAt time.Time) time.Time
	// MayNotify applies the per-device forwarding and verification-code
	// policies that already govern every other way out of the gateway.
	MayNotify func(endpointLineID, endpointMessageID, content string) bool
	Now       func() time.Time
	Proxy     *url.URL
	Transport http.RoundTripper
}

type Runtime struct {
	repository       Repository
	messages         messageevents.Source
	calls            callevents.Source
	client           *client
	logger           *slog.Logger
	now              func() time.Time
	sessionExpiresAt func(time.Time, time.Time) time.Time
	mayNotify        func(string, string, string) bool

	testMu sync.Mutex
	tested map[auth.SessionTokenDigest]time.Time
}

func NewRuntime(
	ctx context.Context,
	repository Repository,
	secrets *secretbox.Box,
	messages messageevents.Source,
	calls callevents.Source,
	options Options,
) (*Runtime, error) {
	if repository == nil || secrets == nil || messages == nil || calls == nil ||
		options.SessionExpiresAt == nil || options.MayNotify == nil {
		return nil, errors.New("Web Push runtime dependencies are required")
	}
	runtime := &Runtime{
		repository:       repository,
		messages:         messages,
		calls:            calls,
		logger:           options.Logger,
		now:              options.Now,
		sessionExpiresAt: options.SessionExpiresAt,
		mayNotify:        options.MayNotify,
		tested:           make(map[auth.SessionTokenDigest]time.Time),
	}
	if runtime.logger == nil {
		runtime.logger = slog.Default()
	}
	if runtime.now == nil {
		runtime.now = time.Now
	}
	runtime.client = newClient(options.Transport, options.Proxy, runtime.now)
	if err := runtime.loadIdentity(ctx, secrets); err != nil {
		return nil, err
	}
	return runtime, nil
}

// loadIdentity opens this gateway's signing key, creating it the first time.
// A database moved to a gateway with another settings key cannot open the old
// one; browsers subscribe again by themselves the next time they open the page.
func (runtime *Runtime) loadIdentity(ctx context.Context, secrets *secretbox.Box) error {
	stored, found, err := runtime.repository.WebPushIdentity(ctx)
	if err != nil {
		return err
	}
	if found {
		if encoded, err := secrets.Open(stored.Nonce, stored.Ciphertext, identityAssociatedData); err == nil {
			if key, err := parseIdentity(encoded); err == nil && key.public == stored.PublicKey {
				runtime.client.setIdentity(key)
				return nil
			}
		}
		runtime.logger.Warn("Web Push identity cannot be opened; creating a new one")
	}
	key, encoded, err := newIdentity()
	if err != nil {
		return err
	}
	nonce, ciphertext, err := secrets.Seal(encoded, identityAssociatedData)
	if err != nil {
		return fmt.Errorf("seal Web Push identity: %w", err)
	}
	if err := runtime.repository.ReplaceWebPushIdentity(ctx, store.WebPushIdentity{
		PublicKey: key.public, Nonce: nonce, Ciphertext: ciphertext,
	}); err != nil {
		return err
	}
	runtime.client.setIdentity(key)
	return nil
}

func (runtime *Runtime) PublicKey() string { return runtime.client.publicKey() }

func (runtime *Runtime) Subscription(
	ctx context.Context,
	session auth.SessionTokenDigest,
) (store.WebPushSubscription, bool, error) {
	return runtime.repository.WebPushSubscription(ctx, session)
}

func (runtime *Runtime) Subscribe(ctx context.Context, subscription store.WebPushSubscription) error {
	if _, err := runtime.client.validate(subscription.Endpoint); err != nil {
		return err
	}
	if _, _, err := subscriptionKeys(subscription.P256DH, subscription.AuthSecret); err != nil {
		return err
	}
	if subscription.QuietFrom < 0 || subscription.QuietFrom > 23 ||
		subscription.QuietTo < 0 || subscription.QuietTo > 23 {
		return ErrInvalidSubscription
	}
	if _, err := time.LoadLocation(subscription.TimeZone); err != nil {
		subscription.TimeZone = ""
	}
	subscription.ID = "webpush_" + rand.Text()
	return runtime.repository.SaveWebPushSubscription(ctx, subscription)
}

func (runtime *Runtime) Unsubscribe(ctx context.Context, session auth.SessionTokenDigest) error {
	return runtime.repository.DeleteWebPushSubscription(ctx, session)
}

// SendTest sends one notification now and reports what the push service said.
// The result is one of accepted, unreachable, gone and rejected.
func (runtime *Runtime) SendTest(ctx context.Context, session auth.SessionTokenDigest) (string, error) {
	subscription, found, err := runtime.repository.WebPushSubscription(ctx, session)
	if err != nil {
		return "", err
	}
	if !found {
		return "", ErrNotSubscribed
	}
	now := runtime.now()
	runtime.testMu.Lock()
	for digest, at := range runtime.tested {
		if now.Sub(at) >= testInterval {
			delete(runtime.tested, digest)
		}
	}
	_, recent := runtime.tested[session]
	runtime.tested[session] = now
	runtime.testMu.Unlock()
	if recent {
		return "", ErrTestTooSoon
	}
	payload, err := json.Marshal(notification{
		Kind: "test", Tag: "nassimhub-push-test", Language: subscription.Language,
	})
	if err != nil {
		return "", err
	}
	err = runtime.send(ctx, subscription, payload, time.Minute)
	if err == nil {
		return "accepted", nil
	}
	if runtime.forgetIfGone(ctx, subscription, err) {
		return "gone", nil
	}
	if errors.Is(err, errUnreachable) || temporary(err) {
		return "unreachable", nil
	}
	runtime.logger.Warn("Web Push test refused", "error", err)
	return "rejected", nil
}

func (runtime *Runtime) send(
	ctx context.Context,
	subscription store.WebPushSubscription,
	payload []byte,
	lifetime time.Duration,
) error {
	ctx, cancel := context.WithTimeout(ctx, deliveryTimeout)
	defer cancel()
	return runtime.client.send(
		ctx, subscription.Endpoint, subscription.P256DH, subscription.AuthSecret, payload, lifetime,
	)
}

func (runtime *Runtime) forgetIfGone(
	ctx context.Context,
	subscription store.WebPushSubscription,
	err error,
) bool {
	var refused *responseError
	if !errors.As(err, &refused) || !refused.gone() {
		return false
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := runtime.repository.ForgetWebPushEndpoint(ctx, subscription.ID, subscription.Endpoint); err != nil {
		runtime.logger.Warn("expired Web Push subscription could not be removed", "error", err)
	}
	return true
}

func temporary(err error) bool {
	var refused *responseError
	return errors.As(err, &refused) && refused.temporary()
}

func (runtime *Runtime) Run(ctx context.Context) {
	if err := runtime.repository.RequeueSendingWebPushes(ctx, runtime.now()); err != nil {
		runtime.logger.Error("Web Push recovery failed", "error", err)
	}
	wake := make(chan struct{}, 1)
	var workers sync.WaitGroup
	workers.Go(func() { outbox.Follow(ctx, wake, runtime.messages.Subscribe) })
	workers.Go(func() { outbox.Follow(ctx, wake, runtime.calls.Subscribe) })
	for ctx.Err() == nil {
		runtime.drain(ctx)
		timer := time.NewTimer(runtime.nextSweep(ctx))
		select {
		case <-ctx.Done():
		case <-wake:
		case <-timer.C:
		}
		timer.Stop()
	}
	workers.Wait()
}

func (runtime *Runtime) nextSweep(ctx context.Context) time.Duration {
	next, found, err := runtime.repository.NextWebPushAttempt(ctx)
	if err != nil || !found {
		return sweepInterval
	}
	return min(max(next.Sub(runtime.now()), 250*time.Millisecond), sweepInterval)
}

func (runtime *Runtime) drain(ctx context.Context) {
	if err := runtime.repository.ExpireVoiceNotes(ctx, runtime.now()); err != nil && ctx.Err() == nil {
		runtime.logger.Warn("Mailbox cleanup unavailable", "error", err)
	}
	if err := runtime.repository.QueueDueReminders(ctx, runtime.now()); err != nil && ctx.Err() == nil {
		runtime.logger.Warn("Reminder queue unavailable", "error", err)
	}
	for ctx.Err() == nil {
		deliveries, err := runtime.repository.PendingWebPushDeliveries(ctx, runtime.now(), batchSize)
		if err != nil {
			if ctx.Err() == nil {
				runtime.logger.Warn("Web Push outbox unavailable", "error", err)
			}
			return
		}
		// One unreachable push service must not hold up the others.
		slots := make(chan struct{}, parallelSends)
		var sends sync.WaitGroup
		for _, delivery := range deliveries {
			slots <- struct{}{}
			sends.Go(func() {
				defer func() { <-slots }()
				runtime.deliver(ctx, delivery)
			})
		}
		sends.Wait()
		if len(deliveries) < batchSize {
			return
		}
	}
}

func (runtime *Runtime) deliver(ctx context.Context, delivery store.WebPushDelivery) {
	attempt := rand.Text()
	claimed, err := runtime.repository.ClaimWebPushDelivery(
		ctx, delivery.EventKey, delivery.Subscription.ID, attempt,
	)
	if err != nil || !claimed {
		if err != nil && ctx.Err() == nil {
			runtime.logger.Warn("Web Push delivery could not be claimed", "error", err)
		}
		return
	}
	latest, err := runtime.repository.ClaimedWebPushDelivery(ctx, delivery.EventKey, delivery.Subscription.ID, attempt)
	status, reason, next := store.NotificationCancelled, "access_removed", time.Time{}
	if err != nil {
		status, reason, next = store.NotificationPending, "recheck_failed", runtime.now().Add(time.Minute)
	} else if latest.EventKey != "" {
		status, reason, next = runtime.attempt(ctx, latest)
	}
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := runtime.repository.FinishWebPushDelivery(
		finish, delivery.EventKey, delivery.Subscription.ID, attempt, status, reason, next,
	); err != nil {
		runtime.logger.Error("Web Push result could not be recorded", "error", err)
	}
	if status == store.NotificationFailed || status == store.NotificationPending {
		runtime.logger.Warn("Web Push not delivered",
			"event_key", delivery.EventKey, "status", status, "reason", reason)
	}
}

// attempt decides everything again at the moment of sending: a retry can run
// hours after the message arrived.
func (runtime *Runtime) attempt(
	ctx context.Context,
	delivery store.WebPushDelivery,
) (status, reason string, next time.Time) {
	now := runtime.now().UTC()
	switch {
	case !delivery.ExpiresAt.After(now):
		return store.NotificationExpired, "expired", time.Time{}
	case !delivery.Eligible:
		return store.NotificationCancelled, "access_removed", time.Time{}
	case !runtime.sessionExpiresAt(delivery.SessionCreatedAt, delivery.SessionLastSeenAt).After(now):
		return store.NotificationCancelled, "session_expired", time.Time{}
	case !delivery.Unseen:
		return store.NotificationCancelled, "already_seen", time.Time{}
	case delivery.EventType == store.NotificationIncomingSMS &&
		!runtime.mayNotify(delivery.EndpointLineID, delivery.EndpointMessageID, delivery.Body):
		return store.NotificationCancelled, "policy", time.Time{}
	}
	payload, err := json.Marshal(notificationFor(delivery, now))
	if err != nil {
		return store.NotificationFailed, "payload", time.Time{}
	}
	err = runtime.send(ctx, delivery.Subscription, payload, delivery.ExpiresAt.Sub(now))
	if err == nil {
		return store.NotificationAccepted, "", time.Time{}
	}
	if runtime.forgetIfGone(ctx, delivery.Subscription, err) {
		return store.NotificationCancelled, "subscription_gone", time.Time{}
	}
	reason = "unreachable"
	var refused *responseError
	if errors.As(err, &refused) {
		reason = fmt.Sprintf("http_%d", refused.status)
	}
	if !errors.Is(err, errUnreachable) && !temporary(err) {
		return store.NotificationFailed, reason, time.Time{}
	}
	if delivery.AttemptCount >= len(retryDelays) {
		return store.NotificationFailed, reason, time.Time{}
	}
	delay := retryDelays[delivery.AttemptCount]
	if refused != nil {
		delay = max(delay, refused.retryAfter)
	}
	next = now.Add(delay)
	if !next.Before(delivery.ExpiresAt) {
		return store.NotificationExpired, reason, time.Time{}
	}
	return store.NotificationPending, reason, next
}

// notification is what the service worker in web/public/nassimhub-sw.js reads.
type notification struct {
	Kind     string `json:"kind"`
	Tag      string `json:"tag"`
	Language string `json:"language,omitempty"`
	ID       string `json:"id,omitempty"`
	Thread   string `json:"thread,omitempty"`
	From     string `json:"from,omitempty"`
	Line     string `json:"line,omitempty"`
	Body     string `json:"body,omitempty"`
	Silent   bool   `json:"silent,omitempty"`
	At       int64  `json:"at,omitempty"`
	// Remote: the message belongs to another NAS and is not in this one's
	// conversations.
	Remote bool `json:"remote,omitempty"`
}

// AnnounceRemote tells the administrators' browsers about a message that a
// paired NAS passed on. It is tried once: the message itself is already stored,
// and its page shows it as unread.
func (runtime *Runtime) AnnounceRemote(ctx context.Context, message store.DirectMessage) {
	audience, err := runtime.repository.WebPushAudience(ctx)
	if err != nil {
		runtime.logger.Warn("Web Push audience unavailable", "error", err)
		return
	}
	now := runtime.now()
	for _, member := range audience {
		if !runtime.sessionExpiresAt(member.SessionCreatedAt, member.SessionLastSeenAt).After(now) {
			continue
		}
		subscription := member.Subscription
		result := notification{
			Kind: "sms", Tag: "nassimhub-remote-" + message.MessageID, Language: subscription.Language,
			Silent: quiet(subscription, now), At: message.OccurredAt.UnixMilli(), Remote: true,
		}
		if message.Kind == store.NotificationMissedCall {
			result.Kind = "missed"
		}
		if subscription.ShowContent {
			result.From = truncate(message.Sender, maximumTitleRunes)
			result.Line = truncate(strings.Trim(message.PeerName+" "+message.LineLabel, " "), maximumTitleRunes)
			result.Body = truncate(message.Body, maximumBodyRunes)
		}
		payload, err := json.Marshal(result)
		if err != nil {
			continue
		}
		if err := runtime.send(ctx, subscription, payload, time.Hour); err != nil {
			if !runtime.forgetIfGone(ctx, subscription, err) {
				runtime.logger.Warn("remote message notification not delivered", "error", err)
			}
		}
	}
}

func notificationFor(delivery store.WebPushDelivery, now time.Time) notification {
	if delivery.EventType == store.NotificationVoicemail {
		return notification{Kind: "voicemail", Tag: delivery.EventKey, Language: delivery.Subscription.Language,
			Silent: quiet(delivery.Subscription, now), At: delivery.OccurredAt.UnixMilli()}
	}
	if delivery.EventType == store.NotificationReminder {
		// Never include a number, sender, message, line or internal record ID.
		return notification{Kind: "reminder", Tag: delivery.EventKey, Language: delivery.Subscription.Language,
			Silent: quiet(delivery.Subscription, now), At: delivery.OccurredAt.UnixMilli()}
	}
	result := notification{
		Kind:     "sms",
		Tag:      "modemdeck-sms-" + delivery.ResourceID,
		Language: delivery.Subscription.Language,
		ID:       delivery.ResourceID,
		Silent:   quiet(delivery.Subscription, now),
		At:       delivery.OccurredAt.UnixMilli(),
	}
	if delivery.EventType == store.NotificationMissedCall {
		result.Kind = "missed"
		result.Tag = "modemdeck-missed-" + delivery.ResourceID
	} else {
		result.Thread = threadReference(delivery.LineID, delivery.Peer)
	}
	if !delivery.Subscription.ShowContent {
		return result
	}
	result.From = delivery.ContactName
	if result.From == "" {
		result.From = delivery.Peer
	}
	result.From = truncate(result.From, maximumTitleRunes)
	result.Line = truncate(delivery.LineLabel, maximumTitleRunes)
	result.Body = truncate(delivery.Body, maximumBodyRunes)
	return result
}

// threadReference lets a tapped notification open its conversation without a
// phone number in the address bar. web/src/state/webPush.ts derives the same
// value from the conversations it has loaded.
func threadReference(lineID, peer string) string {
	digest := sha256.Sum256([]byte(store.MessageThreadKey(lineID, peer)))
	return hex.EncodeToString(digest[:8])
}

func quiet(subscription store.WebPushSubscription, now time.Time) bool {
	from, to := subscription.QuietFrom, subscription.QuietTo
	if from == to {
		return false
	}
	zone, err := time.LoadLocation(subscription.TimeZone)
	if err != nil {
		zone = time.Local
	}
	hour := now.In(zone).Hour()
	if from < to {
		return hour >= from && hour < to
	}
	return hour >= from || hour < to
}

func truncate(value string, maximum int) string {
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) <= maximum {
		return value
	}
	return strings.TrimSpace(string([]rune(value)[:maximum-1])) + "…"
}
