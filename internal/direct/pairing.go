// SPDX-License-Identifier: AGPL-3.0-only
package direct

import (
	"context"
	"crypto/ed25519"
	"errors"
	"time"

	"github.com/human-agent65535/modemdeck/internal/btlite"
	"github.com/human-agent65535/modemdeck/internal/store"
)

const (
	pairingLifetime = 10 * time.Minute
	pairRepublish   = 2 * time.Minute
)

type PairingState string

const (
	PairingWaiting PairingState = "waiting"
	PairingDone    PairingState = "done"
	PairingFailed  PairingState = "failed"
)

// Reasons a pairing failed or is held up.
const (
	PairingNoDHT   = "no_dht"
	PairingExpired = "expired"
	PairingSelf    = "self"
	PairingStorage = "storage"
	PairingOffline = "no_socket"
)

// pairing is one use of a code. Its creator accepts only the first NAS that
// answers, so a code seen by somebody else later is worthless.
type pairing struct {
	code    string // empty on the side that entered it
	channel channel
	expires time.Time
	cancel  context.CancelFunc

	// Guarded by the runtime.
	running bool
	state   PairingState
	reason  string
	peer    string
}

func newPairing(code string) (*pairing, error) {
	p := &pairing{state: PairingWaiting, expires: time.Now().Add(pairingLifetime), cancel: func() {}}
	secret, own, other := []byte(nil), "creator", "guest"
	if code == "" {
		p.code, secret = newCode()
	} else {
		var err error
		if secret, err = parseCode(code); err != nil {
			return nil, err
		}
		own, other = other, own
	}
	p.channel = newChannel(derive(secret, "code", 32), own, other)
	return p, nil
}

// exchange publishes this NAS's identity and waits for the other one's. No
// direct path is needed: both only read and write the DHT.
func (e *endpoint) exchange(ctx context.Context, p *pairing, own contact) (contact, error) {
	ctx, cancel := context.WithDeadline(ctx, p.expires)
	defer cancel()
	ownID := own.id()
	key, salt := p.channel.place(p.channel.other, 0)
	place := [32]byte(key.Public().(ed25519.PublicKey))
	var told contact
	var version int64
	var published time.Time
	publish := func() error {
		version = max(version+1, time.Now().Unix())
		item, err := p.channel.item(own, 0, version)
		if err != nil {
			return err
		}
		return e.lookup(ctx, func(ctx context.Context) error {
			count, err := e.node.Put(ctx, item)
			if err == nil && count == 0 {
				return errors.New("no node stored the record")
			}
			return err
		})
	}
	for {
		var item *btlite.Item
		err := e.lookup(ctx, func(ctx context.Context) error {
			var err error
			item, err = e.node.Get(ctx, place, salt)
			return err
		})
		reason := ""
		if err != nil {
			reason = PairingNoDHT
		}
		var read contact
		if item != nil && p.channel.read(item, &read) == nil && read.validate() == nil {
			id := read.id()
			if id == ownID {
				return contact{}, errors.New(PairingSelf)
			}
			if own.Seen == "" || own.Seen == id {
				told = read
				if own.Seen == "" {
					own.Seen, published = id, time.Time{}
				}
			}
		}
		if time.Since(published) > pairRepublish {
			if publish() == nil {
				published = time.Now()
			} else {
				reason = PairingNoDHT
			}
		}
		if own.Seen != "" && told.Seen == ownID && !published.IsZero() {
			return told, nil
		}
		e.runtime.note(p, reason)
		select {
		case <-ctx.Done():
			return contact{}, ctx.Err()
		case <-time.After(e.timing.pairPoll):
		}
	}
}

func (r *Runtime) note(p *pairing, reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p.state == PairingWaiting {
		p.reason = reason
	}
}

// pair runs p on e, unless it is running or over already.
func (r *Runtime) pair(e *endpoint) {
	r.mu.Lock()
	p := r.pairing
	if p == nil || p.running || p.state != PairingWaiting {
		r.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(e.ctx)
	p.running, p.cancel = true, cancel
	r.mu.Unlock()
	go func() {
		defer cancel()
		told, err := e.exchange(ctx, p, r.contact())
		reason := ""
		if err == nil {
			err = r.repository.AddDirectPeer(context.WithoutCancel(ctx), store.DirectPeer{
				ID: told.id(), Name: cleanName(told.Name), Certificate: told.Certificate,
				ExchangeKey: told.Exchange, NKNAddress: told.NKN, CreatedAt: time.Now(),
			})
			if err != nil {
				r.logger.Error("direct pairing could not be stored", "error", err)
				reason = PairingStorage
			}
		} else if err.Error() == PairingSelf {
			reason = PairingSelf
		} else if !time.Now().Before(p.expires) {
			reason = PairingExpired
		}
		r.mu.Lock()
		p.running = false
		switch {
		case err == nil:
			p.state, p.reason, p.peer = PairingDone, "", told.id()
		case reason != "":
			p.state, p.reason = PairingFailed, reason
		}
		r.mu.Unlock()
		r.changed()
	}()
}

func (r *Runtime) contact() contact {
	r.mu.Lock()
	name := r.settings.Name
	r.mu.Unlock()
	return contact{
		Certificate: r.identity.certificateBytes(),
		Exchange:    r.identity.exchange.PublicKey().Bytes(),
		Name:        name,
		NKN:         r.relayAddress(),
	}
}
