package rustsimbt

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestVoiceCheckRequiresMatchingSIMAndRecentObservation(t *testing.T) {
	now := time.Now()
	v := &VoiceCheck{Epoch: 3}
	v.CheckedAt = now
	v.Result = "volte"
	if v.forLine(3, now) == nil || v.forLine(4, now) != nil || v.forLine(3, now.Add(-time.Second)) != nil || v.forLine(3, now.Add(25*time.Hour)) != nil {
		t.Fatal("voice check leaked across time or SIM change")
	}
	v.Result = "LTE"
	if v.forLine(3, now) != nil {
		t.Fatal("LTE alone cannot confirm voice")
	}
}

func TestIndependentNodePolicy(t *testing.T) {
	f := &Fleet{peers: make(map[string]*managedPeer)}
	for i := range 4 {
		name := "agent-example-" + string(rune('a'+i))
		p := &managedPeer{profile: Profile{Credential: Credential{Agent: name}}, epoch: 5}
		f.peers[name] = p
		id := endpointID(name, 5)
		pol := p.profile.settings()
		if !pol.Sync || !pol.Calls || !pol.Send || f.AllowForward(id) {
			t.Fatal("unsafe default")
		}
		pol.Forward = i == 2
		pol.Calls = i != 1
		pol.Send = i != 3
		p.profile.Policy = &pol
		if !pol.Calls && p.guard(context.Background(), id, true, false) != ErrDenied {
			t.Fatal("call guard")
		}
		if !pol.Send && p.guard(context.Background(), id, true, true) != ErrDenied {
			t.Fatal("send guard")
		}
		if f.AllowForward(id) != pol.Forward || f.AllowForward(endpointID(name, 4)) {
			t.Fatal("wrong line or old SIM")
		}
	}
	if !f.AllowForward("local") || f.AllowForward("nsh:rsh-unknown:5") || (Policy{Forward: true}).valid() {
		t.Fatal("forwarding boundary")
	}
	r := Resources{Busy: 20, Total: 140}
	r.measure(Resources{Busy: 10, Total: 100})
	if r.CPU == nil || *r.CPU != 25 {
		t.Fatal("ticks")
	}
	r.measure(Resources{Busy: 50, Total: 300})
	if r.CPU != nil {
		t.Fatal("restarted counters")
	}
}
func TestOwnerProofBinding(t *testing.T) {
	device, signer, _ := ed25519.GenerateKey(rand.Reader)
	pub, owner, _ := ed25519.GenerateKey(rand.Reader)
	channel := make([]byte, 32)
	id := strings.Repeat("1", 64)
	for _, purpose := range []string{"nas_enroll", "login"} {
		transcript, _ := json.Marshal(map[string]any{"domain": "RustSimHub.Auth.v1", "purpose": purpose, "instance": id, "challenge_id": id, "device_public_key": device, "client_public_key": pub, "kind": "owner", "generation": 1, "session_digest": channel})
		challenge, _ := json.Marshal(map[string]any{"id": id, "transcript": transcript, "device_signature": ed25519.Sign(signer, transcript), "expires_in_seconds": 60})
		sig, e := ownerProof(challenge, device, channel, owner)
		if (e == nil) != (purpose == "nas_enroll") || e == nil && !ed25519.Verify(pub, transcript, sig) {
			t.Fatal("wrong purpose")
		}
		other := make([]byte, 32)
		other[0] = 1
		if _, e = ownerProof(challenge, device, other, owner); e == nil {
			t.Fatal("wrong channel")
		}
	}
}
