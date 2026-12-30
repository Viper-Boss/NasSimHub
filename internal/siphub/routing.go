package siphub

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/human-agent65535/modemdeck/internal/airsimgw"
)

func (r LineRoute) stages() ([][]string, time.Duration) {
	if len(r.Ring) == 0 {
		return nil, 0
	}
	groups := [][]string{r.Ring}
	if r.Sequential {
		groups = nil
		for _, number := range r.Ring {
			groups = append(groups, []string{number})
		}
	}
	if len(r.Fallback) > 0 {
		groups = append(groups, r.Fallback)
	}
	seconds := r.RingSeconds
	if seconds == 0 {
		seconds = max(4, 30/len(groups))
	}
	return groups, time.Duration(seconds) * time.Second
}

func (r LineRoute) canTransfer(from, to string) bool {
	return r.AllowTransfer && from != to && extensionNumber.MatchString(to) &&
		(slices.Contains(r.Ring, to) || slices.Contains(r.Fallback, to))
}

func (g *Gateway) dropPhone(p *ringPhone) {
	if p != nil {
		g.unregister(p.id)
		g.cleanupPhone(p.id)
	}
}

func (g *Gateway) ringOne(ctx context.Context, extension, caller string) *ringPhone {
	id := "nsh-ring-" + uuid.NewString()
	p := &ringPhone{id: id, extension: extension, leg: g.register(id)}
	if err := g.ari.originate(ctx, id, extension, caller); err != nil {
		g.dropPhone(p)
		return nil
	}
	return p
}

// Escalate only while the original caller is still ringing on this line.
// Each wave is torn down before the next one starts; no second answer command.
func (g *Gateway) ringStages(ctx context.Context, identity airsimgw.Identity, route LineRoute, call airsimgw.Call) *ringPhone {
	p, _ := g.ringStagesOutcome(ctx, identity, route, call)
	return p
}

// A failed origination, lost caller or cancelled gateway must never be
// interpreted as permission for another service to answer the call.
func (g *Gateway) ringStagesOutcome(ctx context.Context, identity airsimgw.Identity, route LineRoute, call airsimgw.Call) (*ringPhone, bool) {
	route, _ = route.effective(time.Now())
	caller := call.Number
	if !dialNumber.MatchString(caller) {
		caller = "Unknown"
	}
	groups, interval := route.stages()
	complete := len(groups) > 0
	for i, group := range groups {
		if ctx.Err() != nil {
			return nil, false
		}
		if i > 0 {
			c, err := g.findCall(ctx, identity, call.ID)
			if err != nil || c.Phase != "ringing" || g.backend.Authorize(ctx, identity) != nil {
				return nil, false
			}
		}
		stage, cancel := context.WithTimeout(ctx, interval)
		var phones []ringPhone
		for _, ext := range group {
			if stage.Err() != nil {
				break
			}
			if p := g.ringOne(stage, ext, caller); p != nil {
				g.trackLine(p.id, identity.LineID)
				phones = append(phones, *p)
			}
		}
		complete = complete && len(phones) == len(group)
		winner, ended := g.firstAnswer(stage, identity, call.ID, phones)
		timedOut := stage.Err() == context.DeadlineExceeded
		cancel()
		for _, p := range phones {
			if winner == nil || winner.id != p.id {
				g.dropPhone(&p)
			}
		}
		if winner != nil {
			return winner, false
		}
		if !timedOut && !ended {
			return nil, false
		}
	}
	if !complete || ctx.Err() != nil || g.backend.Authorize(ctx, identity) != nil {
		return nil, false
	}
	c, err := g.findCall(ctx, identity, call.ID)
	return nil, err == nil && c.Phase == "ringing" && ctx.Err() == nil
}

// Double star reserves the following extension digits locally. A single
// star is forwarded to the cellular IVR after the short detection window.
type featureDigits struct {
	value  string
	expiry <-chan time.Time
}

func (d *featureDigits) input(digit string) (forward, target string) {
	if len(digit) != 1 || !strings.Contains("0123456789*#ABCD", digit) {
		return
	}
	if d.value == "" {
		if digit != "*" {
			return digit, ""
		}
		d.value = "*"
		d.expiry = time.After(time.Second)
		return
	}
	if d.value == "*" && digit != "*" {
		*d = featureDigits{}
		return "*" + digit, ""
	}
	if digit == "#" {
		number := strings.TrimPrefix(d.value, "**")
		*d = featureDigits{}
		if strings.HasPrefix(number, "*") && extensionNumber.MatchString(number[1:]) {
			return "", number
		}
		if extensionNumber.MatchString(number) || handoffCode.MatchString(number) {
			return "", number
		}
		return
	}
	// Retain one overflow character so an overlong code never matches its prefix.
	if len(d.value) < 9 {
		d.value += digit
	}
	d.expiry = time.After(6 * time.Second)
	return
}

// Keep the same lease, media socket and recording. Only the phone leg is
// replaced. Detach the original before connecting another endpoint. An
// ambiguous add is removed before attempting to restore the old endpoint.
func (g *Gateway) replacePhone(ctx context.Context, bridge, oldID, newID string) (bool, error) {
	remove := func(id string) error {
		return g.ari.request(ctx, http.MethodPost, "/bridges/"+url.PathEscape(bridge)+"/removeChannel", url.Values{"channel": {id}}, nil)
	}
	if err := remove(oldID); err != nil {
		return false, err
	}
	if err := g.ari.addToBridge(ctx, bridge, newID); err == nil {
		return true, nil
	}
	if err := remove(newID); err != nil && !errors.Is(err, errChannelGone) {
		// Asterisk reports 422 for a channel outside this bridge. Explicit
		// hangup also covers a lost HTTP response after a successful add.
		if end := g.ari.request(ctx, http.MethodDelete, "/channels/"+url.PathEscape(newID), nil, nil); end != nil && !errors.Is(end, errChannelGone) {
			return false, end
		}
	}
	return false, g.ari.addToBridge(ctx, bridge, oldID)
}

func (g *Gateway) serveBridge(ctx context.Context, identity airsimgw.Identity, callID, bridge string, original *ringPhone, fail <-chan error) (result error) {
	var route LineRoute
	for _, r := range g.config.Lines {
		if r.LineID == identity.LineID {
			route = r
			break
		}
	}
	current := original
	backend, _ := g.backend.(handoffBackend)
	ready := backend != nil && g.config.canHandoff(route, current.extension)
	if reporter, ok := g.backend.(handoffReporter); ready && ok {
		if unregister := reporter.SIPHandoffReady(identity, callID); unregister != nil {
			defer unregister()
		}
	}
	var handoff *Handoff
	var handoffDone <-chan struct{}
	var handoffExpiry <-chan time.Time
	var pending *ringPhone
	var consulting bool
	var answered, ended <-chan struct{}
	var expires <-chan time.Time
	clear := func() {
		pending = nil
		consulting = false
		answered, ended, expires = nil, nil, nil
	}
	defer func() {
		// Closing PCM on commit may surface as an RTP error before Done
		// wins the select. Always arbitrate before scheduling any hangup.
		if handoff != nil && !handoff.Cancel() {
			result = errHandedOff
		}
		g.dropPhone(pending)
		if current != original {
			g.dropPhone(current)
		}
	}()
	send := func(digits string) error {
		for _, d := range digits {
			if err := g.backend.CallAction(ctx, identity, callID, "dtmf", string(d), uuid.NewString()); err != nil {
				return fmt.Errorf("SIP DTMF: %w", err)
			}
		}
		return nil
	}
	var feature featureDigits
	tick := time.NewTicker(4 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-current.leg.ended:
			return nil
		case err := <-fail:
			return err
		case <-handoffExpiry:
			handoff.Cancel()
			handoffExpiry = nil
		case <-handoffDone:
			if handoff.Committed() {
				return errHandedOff
			}
			handoff, handoffDone, handoffExpiry = nil, nil, nil
		case <-feature.expiry:
			if feature.value == "*" {
				if err := send("*"); err != nil {
					return err
				}
			}
			feature = featureDigits{}
		case digit := <-current.leg.dtmf:
			if len(digit) != 1 || !strings.Contains("0123456789*#ABCD", digit) {
				continue
			}
			pass, target := digit, ""
			if route.AllowTransfer {
				pass, target = feature.input(digit)
			}
			if err := send(pass); err != nil {
				return err
			}
			if target == "" || pending != nil || handoff != nil || g.backend.Authorize(ctx, identity) != nil {
				continue
			}
			if ready && handoffCode.MatchString(target) && g.config.canHandoff(route, current.extension) {
				legCtx := context.WithValue(ctx, phoneEndedKey{}, (<-chan struct{})(current.leg.ended))
				h, err := backend.BeginSIPHandoff(legCtx, identity, callID, target)
				if h != nil {
					if err != nil {
						if !h.Cancel() {
							return errHandedOff
						}
						continue
					}
					handoff, handoffDone = h, h.Done()
					handoffExpiry = time.After(90 * time.Second)
				}
			} else if route.canTransfer(current.extension, strings.TrimPrefix(target, "*")) {
				consulting = strings.HasPrefix(target, "*")
				target = strings.TrimPrefix(target, "*")
				pending = g.ringOne(ctx, target, current.extension)
				if pending != nil {
					g.trackLine(pending.id, identity.LineID)
					answered, ended = pending.leg.answered, pending.leg.ended
					expires = time.After(20 * time.Second)
				}
			}
		case <-ended:
			g.dropPhone(pending)
			clear()
		case <-expires:
			g.dropPhone(pending)
			clear()
		case <-answered:
			select {
			case <-current.leg.ended:
				return nil
			default:
			}
			select {
			case <-pending.leg.ended:
				g.dropPhone(pending)
				clear()
				continue
			default:
			}
			if err := g.backend.KeepCall(ctx, identity, callID); err != nil {
				return err
			}
			if err := g.backend.Authorize(ctx, identity); err != nil {
				return err
			}
			var moved bool
			var err error
			if consulting {
				feature = featureDigits{}
				moved, err = g.consult(ctx, identity, callID, bridge, current, pending, fail)
			} else {
				moved, err = g.replacePhone(ctx, bridge, current.id, pending.id)
			}
			if err != nil {
				return err
			}
			if moved {
				old := current
				current = pending
				feature = featureDigits{}
				g.dropPhone(old)
			} else {
				g.dropPhone(pending)
			}
			clear()
		case <-tick.C:
			if err := g.backend.KeepCall(ctx, identity, callID); err != nil {
				return err
			}
			call, err := g.findCall(ctx, identity, callID)
			if err != nil || call.Phase != "active" {
				return airsimgw.ErrNotFound
			}
		}
	}
}
