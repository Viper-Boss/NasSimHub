package siphub

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"sync"

	"github.com/human-agent65535/modemdeck/internal/airsimgw"
)

var (
	ErrHandoffClosed = errors.New("SIP handoff is no longer pending")
	errHandedOff     = errors.New("SIP call handed off")
	handoffCode      = regexp.MustCompile("^[0-9]{6}$")
)

// A backend may offer a short-lived code to an authenticated client. Only
// the current SIP phone can redeem it, on its own line and active call.
type handoffBackend interface {
	BeginSIPHandoff(ctx context.Context, identity airsimgw.Identity, callID, code string) (*Handoff, error)
}

type handoffReporter interface {
	SIPHandoffReady(identity airsimgw.Identity, callID string) func()
}

func (c Configuration) canHandoff(route LineRoute, extension string) bool {
	phone, ok := c.Extension(extension)
	return c.Enabled && route.AllowTransfer && ok &&
		(slices.Contains(route.Ring, extension) || slices.Contains(route.Fallback, extension) ||
			slices.Contains(phone.AllowedLines, route.LineID))
}

type phoneEndedKey struct{}

// Handoff serializes the final media/lease swap with cancellation and
// gateway cleanup. A failed attempt is terminal, leaving the SIP call intact.
type Handoff struct {
	mu        sync.Mutex
	ctx       context.Context
	ended     <-chan struct{}
	done      chan struct{}
	committed bool
}

// NewHandoff takes the original context supplied to BeginSIPHandoff so that
// even an immediate commit sees a phone hangup before the bridge loop resumes.
func NewHandoff(ctx context.Context) *Handoff {
	ended, _ := ctx.Value(phoneEndedKey{}).(<-chan struct{})
	return &Handoff{ctx: ctx, ended: ended, done: make(chan struct{})}
}

func (h *Handoff) Done() <-chan struct{} { return h.done }

// PhoneActive can be checked again inside Commit immediately before the
// swap, after waiting for a lease lock or an authoritative call lookup.
func (h *Handoff) PhoneActive() bool {
	select {
	case <-h.done:
		return false
	case <-h.ended:
		return false
	case <-h.ctx.Done():
		return false
	default:
		return true
	}
}

func (h *Handoff) Committed() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.committed
}

func (h *Handoff) Commit(commit func() error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	select {
	case <-h.done:
		return ErrHandoffClosed
	default:
	}
	defer close(h.done)
	if !h.PhoneActive() || commit == nil {
		return ErrHandoffClosed
	}
	if err := commit(); err != nil {
		return err
	}
	h.committed = true
	return nil
}

// Cancel returns false if ownership has already passed to the client.
func (h *Handoff) Cancel() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	select {
	case <-h.done:
	default:
		close(h.done)
	}
	return !h.committed
}
