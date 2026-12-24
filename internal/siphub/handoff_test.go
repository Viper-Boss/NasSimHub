package siphub

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/airsimgw"
)

type bridgeBackend struct {
	airsimgw.Backend
	ready, unregistered chan struct{}
	codes               chan string
	attempts            chan *Handoff
	sent                chan string
}

func (b *bridgeBackend) Authorize(context.Context, airsimgw.Identity) error { return nil }
func (b *bridgeBackend) SIPHandoffReady(_ airsimgw.Identity, _ string) func() {
	close(b.ready)
	return func() { close(b.unregistered) }
}
func (b *bridgeBackend) BeginSIPHandoff(ctx context.Context, id airsimgw.Identity, callID, code string) (*Handoff, error) {
	if id.LineID != "line_a" || id.PairingID != "source" || callID != "call-a" {
		return nil, airsimgw.ErrForbidden
	}
	b.codes <- code
	if code == "000000" {
		return nil, airsimgw.ErrConflict
	}
	h := NewHandoff(ctx)
	b.attempts <- h
	return h, nil
}
func (b *bridgeBackend) CallAction(_ context.Context, _ airsimgw.Identity, _, _, digits, _ string) error {
	b.sent <- digits
	return nil
}

func TestHandoffPermissions(t *testing.T) {
	c := house()
	r := c.Lines[0]
	if c.canHandoff(r, "201") {
		t.Fatal("disabled route accepted")
	}
	r.AllowTransfer = true
	r.Ring = []string{"201"}
	if c.canHandoff(r, "203") || c.canHandoff(r, "999") {
		t.Fatal("extension not authorized for this line")
	}
	r.Fallback = []string{"203"}
	for _, ext := range []string{"201", "202", "203"} {
		if !c.canHandoff(r, ext) {
			t.Fatal("ring, outbound or fallback extension blocked", ext)
		}
	}
}

func TestHandoffHangupWhileCheckingLease(t *testing.T) {
	ended := make(chan struct{})
	h := NewHandoff(context.WithValue(t.Context(), phoneEndedKey{}, (<-chan struct{})(ended)))
	err := h.Commit(func() error {
		close(ended)
		if !h.PhoneActive() {
			return ErrHandoffClosed
		}
		return nil
	})
	if !errors.Is(err, ErrHandoffClosed) || h.Committed() || !h.Cancel() {
		t.Fatal("hangup missed during lease check")
	}
}

func TestBridgeHandoff(t *testing.T) {
	for _, action := range []string{"commit", "reject", "end", "media-failure", "shutdown"} {
		t.Run(action, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			b := &bridgeBackend{
				ready: make(chan struct{}), unregistered: make(chan struct{}),
				codes: make(chan string, 4), attempts: make(chan *Handoff, 4), sent: make(chan string, 32),
			}
			config := house()
			config.Lines[0].AllowTransfer = true
			g := Gateway{backend: b, config: config}
			p := &ringPhone{id: "p", extension: "201", leg: newPhoneLeg()}
			fail := make(chan error, 1)
			result := make(chan error, 1)
			go func() {
				id := airsimgw.Identity{LineID: "line_a", PairingID: "source"}
				result <- g.serveBridge(ctx, id, "call-a", "bridge", p, fail)
			}()
			input := func(digits string) {
				for _, d := range digits {
					select {
					case p.leg.dtmf <- string(d):
					case <-ctx.Done():
						t.Fatal("bridge not accepting digits")
					}
				}
			}
			select {
			case <-b.ready:
			case <-ctx.Done():
				t.Fatal("unregistered bridge")
			}
			input("**000000#**032145#")
			var h *Handoff
			select {
			case h = <-b.attempts:
			case <-ctx.Done():
				t.Fatal("correct code not accepted after busy")
			}
			if <-b.codes != "000000" || <-b.codes != "032145" {
				t.Fatal("unexpected code")
			}
			input("**222222#**202#5")
			select {
			case d := <-b.sent:
				if d != "5" || len(b.codes) != 0 {
					t.Fatal("pending transfer overlapped or digits leaked")
				}
			case <-ctx.Done():
				t.Fatal("lost original phone")
			}
			switch action {
			case "commit":
				// An RTP failure during the swap must not trigger cellular cleanup.
				if err := h.Commit(func() error { fail <- io.EOF; return nil }); err != nil {
					t.Fatal(err)
				}
			case "reject":
				if err := h.Commit(func() error { return io.EOF }); !errors.Is(err, io.EOF) {
					t.Fatal(err)
				}
				input("6")
				select {
				case d := <-b.sent:
					if d != "6" {
						t.Fatal("unexpected digit")
					}
				case <-ctx.Done():
					t.Fatal("original phone not retained on failure")
				}
				close(p.leg.ended)
			case "end":
				close(p.leg.ended)
				if !errors.Is(h.Commit(func() error { t.Fatal("ended phone committed"); return nil }), ErrHandoffClosed) {
					t.Fatal("ended phone not rejected")
				}
			case "media-failure":
				fail <- io.EOF
			case "shutdown":
				cancel()
			}
			select {
			case err := <-result:
				if errors.Is(err, errHandedOff) != (action == "commit") || h.Committed() != (action == "commit") {
					t.Fatal("wrong cleanup outcome", err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("bridge blocked during handoff")
			}
			select {
			case <-b.unregistered:
			default:
				t.Fatal("bridge still advertised")
			}
			if err := h.Commit(func() error { t.Fatal("replay accepted"); return nil }); !errors.Is(err, ErrHandoffClosed) {
				t.Fatal(err)
			}
		})
	}
}
