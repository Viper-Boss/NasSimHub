package siphub

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/human-agent65535/modemdeck/internal/airsimgw"
)

type integrationBackend struct {
	mu             sync.Mutex
	active         map[string]airsimgw.Call
	owners         map[string]string
	dials, answers []string
	uplink         map[string]int
	accept         string
	transferred    string
	staleHangup    bool
	returnedOwner  string
	dtmf           int
}

func (b *integrationBackend) BeginSIPHandoff(ctx context.Context, id airsimgw.Identity, callID, code string) (*Handoff, error) {
	if code != "042619" || id.LineID != "sim-a" || b.KeepCall(ctx, id, callID) != nil {
		return nil, airsimgw.ErrForbidden
	}
	h := NewHandoff(ctx)
	go func() {
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				h.Cancel()
				return
			case <-h.Done():
				return
			case <-tick.C:
				if _, err := os.Stat(b.accept); err != nil {
					continue
				}
				_ = h.Commit(func() error {
					b.mu.Lock()
					defer b.mu.Unlock()
					if b.owners[callID] != id.PairingID || b.active[callID].LineID != id.LineID {
						return airsimgw.ErrConflict
					}
					b.transferred = callID
					b.owners[callID] = "test-client"
					return nil
				})
				return
			}
		}
	}()
	return h, nil
}

func (b *integrationBackend) Authorize(_ context.Context, id airsimgw.Identity) error {
	if id.UserID == "test-owner" && (id.LineID == "sim-a" || id.LineID == "sim-b") {
		return nil
	}
	return airsimgw.ErrForbidden
}
func (b *integrationBackend) Line(context.Context, airsimgw.Identity) (airsimgw.Line, error) {
	return airsimgw.Line{}, nil
}
func (b *integrationBackend) Calls(_ context.Context, id airsimgw.Identity, _ int) ([]airsimgw.Call, []airsimgw.Call, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var live []airsimgw.Call
	for _, call := range b.active {
		if call.LineID == id.LineID {
			live = append(live, call)
		}
	}
	return live, nil, nil
}
func (b *integrationBackend) Dial(_ context.Context, id airsimgw.Identity, number, _ string) (airsimgw.Call, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, call := range b.active {
		if call.LineID == id.LineID {
			return airsimgw.Call{}, airsimgw.ErrConflict
		}
	}
	call := airsimgw.Call{ID: uuid.NewString(), LineID: id.LineID, Number: number, Direction: "outgoing", Phase: "active", MediaAvailable: true}
	b.active[call.ID] = call
	b.owners[call.ID] = id.PairingID
	b.dials = append(b.dials, id.LineID+":"+number)
	return call, nil
}
func (b *integrationBackend) CallAction(_ context.Context, id airsimgw.Identity, callID, action, _, _ string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if action == "hangup" && callID == b.transferred && (b.returnedOwner == "" || b.returnedOwner != id.PairingID) {
		b.staleHangup = true
	}
	if action == "dtmf" {
		b.dtmf++
	}
	call, ok := b.active[callID]
	if !ok || call.LineID != id.LineID {
		return airsimgw.ErrNotFound
	}
	if action == "answer" && call.Phase == "ringing" {
		call.Phase = "active"
		call.MediaAvailable = true
		b.active[callID] = call
		b.owners[callID] = id.PairingID
		b.answers = append(b.answers, id.LineID)
		return nil
	}
	if b.owners[callID] != id.PairingID {
		return airsimgw.ErrConflict
	}
	if action == "hangup" {
		delete(b.active, callID)
		delete(b.owners, callID)
	}
	return nil
}
func (b *integrationBackend) KeepCall(_ context.Context, id airsimgw.Identity, callID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.owners[callID] != id.PairingID {
		return airsimgw.ErrConflict
	}
	return nil
}
func (b *integrationBackend) Messages(context.Context, airsimgw.Identity, time.Time, int) ([]airsimgw.Message, error) {
	return nil, nil
}
func (b *integrationBackend) SendMessage(context.Context, airsimgw.Identity, string, string, string) error {
	return airsimgw.ErrForbidden
}
func (b *integrationBackend) AttachPCM(_ context.Context, id airsimgw.Identity, callID string) (airsimgw.PCMStream, error) {
	if err := b.KeepCall(context.Background(), id, callID); err != nil {
		return nil, err
	}
	return &integrationPCM{backend: b, line: id.LineID, done: make(chan struct{})}, nil
}
func (b *integrationBackend) incoming() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for line, number := range map[string]string{"sim-a": "100861", "sim-b": "100102"} {
		call := airsimgw.Call{ID: uuid.NewString(), LineID: line, Number: number, Direction: "incoming", Phase: "ringing"}
		b.active[call.ID] = call
	}
}

type integrationPCM struct {
	backend *integrationBackend
	line    string
	done    chan struct{}
	once    sync.Once
}

func (p *integrationPCM) SampleRate() int       { return 16000 }
func (p *integrationPCM) FrameBytes() int       { return 640 }
func (p *integrationPCM) Done() <-chan struct{} { return p.done }
func (p *integrationPCM) Close()                { p.once.Do(func() { close(p.done) }) }
func (p *integrationPCM) ReadDownlink(ctx context.Context) ([]byte, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-p.done:
		return nil, io.EOF
	case <-time.After(20 * time.Millisecond):
	}
	value := uint16(1200)
	if p.line == "sim-b" {
		value = 2500
	}
	frame := make([]byte, 640)
	for i := 0; i < len(frame); i += 2 {
		binary.LittleEndian.PutUint16(frame[i:], value)
	}
	return frame, nil
}
func (p *integrationPCM) WriteUplink(_ context.Context, frame []byte) error {
	if len(frame) != 640 {
		return errors.New("invalid frame")
	}
	if binary.LittleEndian.Uint16(frame) > 0 {
		p.backend.mu.Lock()
		p.backend.uplink[p.line]++
		p.backend.mu.Unlock()
	}
	return nil
}

// This opt-in test drives a real loopback Asterisk fixture and four SIP
// protocol clients. The cellular leg is simulated so it incurs no phone calls.
func TestAsteriskCellularGateway(t *testing.T) {
	root := os.Getenv("NASSIMHUB_SIP_TEST_ROOT")
	client := os.Getenv("NASSIMHUB_SIP_TEST_CLIENT")
	if root == "" || client == "" {
		t.Skip("requires isolated Asterisk fixture")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	trigger := filepath.Join(root, "incoming-trigger")
	b := &integrationBackend{active: map[string]airsimgw.Call{}, owners: map[string]string{}, uplink: map[string]int{}, accept: trigger + ".accept"}
	m, err := NewManager(filepath.Join(root, "state"), Configuration{}, b, "http://127.0.0.1:18088/ari", "test", "TestFixtureARIOnly2026", nil)
	if err != nil {
		t.Fatal(err)
	}
	m.Start(ctx)
	defer m.Close()
	config := m.Snapshot(ctx).Configuration
	config.Extensions = append(config.Extensions, Extension{Number: "203", Name: "Guest room"})
	config.Lines[0].Ring = append(config.Lines[0].Ring, "203")
	config.Lines[0].AllowTransfer = true
	config.Extensions = append(config.Extensions, Extension{Number: "204", Name: "Fallback test"})
	config.Lines[1].Fallback = []string{"202"}
	config.Lines[1].Ring = []string{"204"}
	config.Lines[1].RingSeconds = 4
	issued, err := m.Apply(ctx, m.Snapshot(ctx).Revision, config)
	if err != nil {
		t.Fatalf("real ARI reload failed: %v", err)
	}
	if len(issued["203"]) < 20 || m.Snapshot(ctx).Configuration.Extensions[2].Password != "" {
		t.Fatal("password management")
	}
	deadline := time.Now().Add(8 * time.Second)
	for !m.Snapshot(ctx).Connected && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if !m.Snapshot(ctx).Connected {
		t.Fatal("ARI websocket not connected")
	}
	go func() {
		for ctx.Err() == nil {
			if _, err := os.Stat(trigger); err == nil {
				b.incoming()
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		// Simulate a carrier dropping an established call. The desk phone
		// sends no hangup, and the transferred SIM A must remain untouched.
		for ctx.Err() == nil {
			if _, err := os.Stat(trigger + ".drop-b"); err == nil {
				b.mu.Lock()
				for id, call := range b.active {
					if call.LineID == "sim-b" && call.Phase == "active" {
						delete(b.active, id)
						delete(b.owners, id)
					}
				}
				b.mu.Unlock()
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()
	command := exec.CommandContext(ctx, "python3", client, trigger)
	reverseDone := make(chan error, 1)
	go func() {
		for {
			if _, e := os.Stat(trigger + ".return"); e == nil {
				break
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(50 * time.Millisecond):
			}
		}
		b.mu.Lock()
		call := b.transferred
		b.mu.Unlock()
		move := func(ctx context.Context, id airsimgw.Identity) (airsimgw.PCMStream, error) {
			b.mu.Lock()
			if b.owners[call] != "test-client" || b.active[call].LineID != id.LineID || b.staleHangup {
				b.mu.Unlock()
				return nil, airsimgw.ErrConflict
			}
			b.returnedOwner = id.PairingID
			b.owners[call] = id.PairingID
			b.mu.Unlock()
			return b.AttachPCM(ctx, id, call)
		}
		if err := m.TransferToDesk(ctx, "sim-a", call, "203", move); err == nil {
			reverseDone <- errors.New("rejected SIP leg took control")
			return
		}
		b.mu.Lock()
		intact := b.returnedOwner == "" && b.owners[call] == "test-client" && b.active[call].LineID == "sim-a"
		b.mu.Unlock()
		if !intact {
			reverseDone <- errors.New("rejection lost original call")
			return
		}
		if err := m.TransferToDesk(ctx, "sim-a", call, "201", move); err != nil {
			reverseDone <- err
			return
		}
		for {
			if _, e := os.Stat(trigger + ".end-return"); e == nil {
				break
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(50 * time.Millisecond):
			}
		}
		b.mu.Lock()
		delete(b.active, call)
		delete(b.owners, call)
		b.mu.Unlock()
		reverseDone <- nil
	}()
	command.Env = append(os.Environ(), "SIP_FIXTURE_GUEST_PASSWORD="+issued["203"], "SIP_FIXTURE_FOURTH_PASSWORD="+issued["204"])
	output, err := command.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-reverseDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	dials := strings.Join(b.dials, ",")
	for _, want := range []string{"sim-a:10086", "sim-b:10010", "sim-a:10010", "sim-b:10012"} {
		if !strings.Contains(dials, want) {
			t.Fatalf("missing %s in %s", want, dials)
		}
	}
	if len(b.answers) != 2 || b.uplink["sim-a"] < 5 || b.uplink["sim-b"] < 5 {
		t.Fatalf("answers=%v audio=%v", b.answers, b.uplink)
	}
	if b.dtmf != 0 || b.staleHangup || b.transferred == "" || b.returnedOwner == "" || len(b.active) != 0 {
		t.Fatalf("unexpected DTMF=%d stale=%t transferred=%t returned=%t active=%d", b.dtmf, b.staleHangup, b.transferred != "", b.returnedOwner != "", len(b.active))
	}
}
