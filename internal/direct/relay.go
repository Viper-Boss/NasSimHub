// SPDX-License-Identifier: AGPL-3.0-only
package direct

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"time"

	"github.com/quic-go/quic-go"
)

// RelayType names these messages among others on the same NKN identity.
const (
	RelayType    = "homesim.direct.v1"
	relayTimeout = 20 * time.Second
	maxEnvelope  = 128 << 10
)

var errUnreachable = errors.New("the other NAS cannot be reached")

// Relay carries sealed messages when no direct path exists. NKN is one.
type Relay interface {
	// Address is empty while the relay is not ready. It must not block.
	Address() string
	Send(ctx context.Context, to string, data []byte) error
}

// envelope is a message that somebody else carries. The carrier learns who
// talks to whom, and nothing else.
type envelope struct {
	Type   string `json:"type"`
	From   string `json:"from"`
	ID     string `json:"id"`
	Answer bool   `json:"answer,omitempty"`
	Data   []byte `json:"data"`
}

func (c channel) wrap(id string, isAnswer bool, value any) ([]byte, error) {
	plain, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return json.Marshal(envelope{RelayType, c.own, id, isAnswer, c.seal(plain, relayLabel(id, isAnswer))})
}

func (c channel) unwrap(e envelope, value any) error {
	plain, err := c.open(e.Data, relayLabel(e.ID, e.Answer))
	if err != nil {
		return err
	}
	return json.Unmarshal(plain, value)
}

func relayLabel(id string, isAnswer bool) string {
	if isAnswer {
		return "relay answer " + id
	}
	return "relay " + id
}

func (r *Runtime) relayAddress() string {
	if r.relay == nil {
		return ""
	}
	if address := r.relay.Address(); len(address) <= maxNKNAddress {
		return address
	}
	return ""
}

// ReceiveRelay handles data that arrived over NKN from address. It reports
// whether the data was meant for this package.
func (r *Runtime) ReceiveRelay(address string, data []byte) bool {
	var e envelope
	if len(data) > maxEnvelope || json.Unmarshal(data, &e) != nil || e.Type != RelayType {
		return false
	}
	r.mu.Lock()
	enabled, waiting := r.settings.Enabled, r.waiting[e.From+" "+e.ID]
	r.mu.Unlock()
	if !enabled {
		return true
	}
	if e.Answer {
		if waiting != nil {
			select {
			case waiting <- e:
			default:
			}
		}
		return true
	}
	select {
	case r.relayed <- struct{}{}:
	default:
		return true // Overloaded: the sender tries again.
	}
	go func() {
		defer func() { <-r.relayed }()
		if reply := r.handleEnvelope(e, address); reply != nil {
			ctx, cancel := context.WithTimeout(context.Background(), relayTimeout)
			defer cancel()
			_ = r.relay.Send(ctx, address, reply)
		}
	}()
	return true
}

func (r *Runtime) handleEnvelope(e envelope, address string) []byte {
	p := r.peer(e.From)
	if p == nil || len(e.ID) > 64 {
		return nil
	}
	var m message
	if p.channel.unwrap(e, &m) != nil {
		return nil
	}
	r.contacted(p.ID, address, true)
	reply, err := p.channel.wrap(e.ID, true, r.handle(p.ID, m, false))
	if err != nil {
		return nil
	}
	return reply
}

// sendRelayed tries NKN and then every NAS that both sides may know.
func (r *Runtime) sendRelayed(ctx context.Context, id string, m message) (answer, error) {
	p := r.peer(id)
	if p == nil {
		return answer{}, errUnreachable
	}
	m.At = time.Now().Unix()
	number := rand.Text()
	data, err := p.channel.wrap(number, false, m)
	if err != nil {
		return answer{}, err
	}
	var result answer
	if p.NKNAddress != "" && r.relayAddress() != "" {
		start := time.Now()
		if e, err := r.overNKN(ctx, p, number, data); err == nil && p.channel.unwrap(e, &result) == nil {
			if m.Kind == kindEvent || m.Kind == kindProbe {
				r.routeResult(id, "nkn", start)
			}
			r.contacted(id, "", true)
			return result, nil
		}
	}
	for _, conn := range r.others(id) {
		start := time.Now()
		carried, err := request(ctx, conn, message{Kind: kindRelay, Peer: id, Data: data})
		var e envelope
		if err != nil || !carried.OK || json.Unmarshal(carried.Data, &e) != nil ||
			!e.Answer || e.ID != number || p.channel.unwrap(e, &result) != nil {
			continue
		}
		if m.Kind == kindEvent || m.Kind == kindProbe {
			r.routeResult(id, "peer", start)
		}
		r.contacted(id, "", true)
		return result, nil
	}
	return answer{}, errUnreachable
}

func (r *Runtime) overNKN(ctx context.Context, p *peer, number string, data []byte) (envelope, error) {
	ctx, cancel := context.WithTimeout(ctx, relayTimeout)
	defer cancel()
	waiting := make(chan envelope, 1)
	key := p.ID + " " + number
	r.mu.Lock()
	r.waiting[key] = waiting
	r.mu.Unlock()
	defer func() { r.mu.Lock(); delete(r.waiting, key); r.mu.Unlock() }()
	if err := r.relay.Send(ctx, p.NKNAddress, data); err != nil {
		return envelope{}, err
	}
	select {
	case e := <-waiting:
		return e, nil
	case <-ctx.Done():
		return envelope{}, ctx.Err()
	}
}

// others are the connected peers that may be able to pass a message on.
func (r *Runtime) others(id string) []*quic.Conn {
	e := r.active()
	if e == nil {
		return nil
	}
	e.mu.Lock()
	links := make([]*link, 0, len(e.links))
	for _, l := range e.links {
		if l.id != id {
			links = append(links, l)
		}
	}
	e.mu.Unlock()
	var out []*quic.Conn
	for _, l := range links {
		if conn := l.current(); conn != nil {
			out = append(out, conn)
		}
	}
	return out
}

// carry passes a sealed message between two peers of this NAS, if its owner
// has allowed that.
func (r *Runtime) carry(m message) answer {
	r.mu.Lock()
	allowed := r.settings.Relay
	r.mu.Unlock()
	if !allowed {
		return answer{Error: "relay_off"}
	}
	conn := r.connection(m.Peer)
	if conn == nil {
		return answer{Error: "not_connected"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), relayTimeout)
	defer cancel()
	result, err := request(ctx, conn, message{Kind: kindRelayed, Data: m.Data})
	if err != nil {
		return answer{Error: "not_connected"}
	}
	return answer{OK: result.OK, Data: result.Data}
}
