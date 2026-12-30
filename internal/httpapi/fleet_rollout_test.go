package httpapi

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/autoupdate"
	"github.com/human-agent65535/modemdeck/internal/rustsimbt"
	"github.com/human-agent65535/modemdeck/internal/rustsimlan"
)

type fakeRolloutSource struct{ digest string }

func (m *fakeRolloutSource) StableSet(_ context.Context, installed uint64) (autoupdate.StableSet, error) {
	if installed >= 227 {
		return autoupdate.StableSet{}, nil
	}
	return autoupdate.StableSet{Tag: "stable", Epoch: 227, Digests: map[string]string{"board": m.digest}}, nil
}
func (*fakeRolloutSource) StableFile(_ context.Context, _ autoupdate.StableSet, board string) ([]byte, uint64, string, error) {
	return []byte(board), 227, "manifest", nil
}
func (*fakeRolloutSource) Learn(string, string) {}

type rollFixture struct {
	*fleetRollout
	devices []rustsimbt.DeviceView
	started []string
	reply   rustsimlan.UpdateReceipt
}

func scenario(t *testing.T) *rollFixture {
	t.Helper()
	f := &rollFixture{fleetRollout: &fleetRollout{path: filepath.Join(t.TempDir(), "rollout.json"), busy: &sync.Mutex{}, source: &fakeRolloutSource{digest: "a"}}}
	f.load()
	ids := []string{"A", "B", "C", "D"}
	for _, id := range ids {
		f.devices = append(f.devices, rustsimbt.DeviceView{ID: id, Online: true, Registered: true, UpdateAuthorized: true, LineEpoch: 1, Paths: rustsimbt.Paths{WiFi: &rustsimbt.NetworkRoute{Certificate: id, Address: id}}, Resources: rustsimbt.Resources{Version: 226}, Seen: time.Now()})
	}
	f.list = func() []rustsimbt.DeviceView { return f.devices }
	f.receipt = func(context.Context, string, rustsimbt.UpdateTarget) (rustsimlan.UpdateReceipt, error) {
		return f.reply, nil
	}
	f.send = func(_ context.Context, id string, data []byte, manifest string, _ rustsimbt.UpdateTarget) (rustsimlan.UpdateReceipt, error) {
		if manifest == "" {
			if id == "B" && string(data) == autoupdate.Boards[0] {
				return rustsimlan.UpdateReceipt{}, rustsimlan.ErrWrongPackage
			}
			trial := uint64(50)
			return rustsimlan.UpdateReceipt{Verified: true, Epoch: 227, Manifest: "manifest", State: "preview", Space: &rustsimlan.SpacePlan{Protected: []uint64{226}, Trial: &trial, Free: 100}}, nil
		}
		if f.snapshot().Stage != "submit" {
			t.Fatal("no durable intent")
		}
		f.started = append(f.started, id)
		f.reply = rustsimlan.UpdateReceipt{State: "received", Phase: "confirmed", Epoch: 227, Manifest: "manifest", Request: "receipt-" + id}
		return f.reply, nil
	}
	if !f.change("rollout_save", rolloutChange{IDs: ids}) {
		t.Fatal("save")
	}
	return f
}
func (f *rollFixture) sample(t *testing.T, stamp time.Time) {
	for i := range f.devices {
		f.devices[i].Seen = stamp
	}
	f.tick(t.Context(), stamp)
}
func TestRolloutCanaryThenThree(t *testing.T) {
	f := scenario(t)
	for i, id := range []string{"A", "B", "C", "D"} {
		start := time.Now()
		f.sample(t, start)
		if len(f.started) != i+1 || f.started[i] != id {
			t.Fatal(f.started, f.snapshot())
		}
		f.devices[i].Resources.Version = 227
		duration := 45
		if i == 0 {
			duration = 120
		}
		for elapsed := 0; elapsed <= duration; elapsed += 15 {
			f.sample(t, start.Add(time.Duration(elapsed)*time.Second))
			if elapsed < duration && f.snapshot().StableSeconds != int64(elapsed) {
				t.Fatal("incorrect confirmed sample interval", f.snapshot())
			}
			if elapsed < duration && f.snapshot().Index != i {
				t.Fatal("advanced early", f.snapshot())
			}
		}
		if f.snapshot().Index != i+1 || f.snapshot().StableSeconds != 0 {
			t.Fatal("missing progress", f.snapshot())
		}
	}
	if p := f.snapshot(); p.Stage != "done" || len(f.started) != 4 {
		t.Fatal(p)
	}
}
func TestRolloutBlocksUnsafeProgress(t *testing.T) {
	for _, cause := range []string{"rollback", "receipt", "grant", "changed", "timeout", "reboot", "lost", "stale", "offline", "operator", "release", "busy", "space"} {
		t.Run(cause, func(t *testing.T) {
			f := scenario(t)
			now := time.Now()
			if cause == "lost" || cause == "space" {
				send := f.send
				f.send = func(c context.Context, id string, b []byte, m string, x rustsimbt.UpdateTarget) (rustsimlan.UpdateReceipt, error) {
					r, e := send(c, id, b, m, x)
					if m != "" {
						return r, errors.New("lost reply")
					}
					if cause == "space" {
						r.Space.Free = 0
					}
					return r, e
				}
			}
			if cause == "busy" {
				f.devices[0].InCall = true
			}
			f.sample(t, now)
			f.devices[0].Resources.Version = 227
			switch cause {
			case "rollback":
				f.reply.Phase = "restored"
			case "receipt":
				f.reply.Request = "stale"
			case "grant":
				f.devices[0].UpdateAuthorized = false
			case "changed":
				f.devices[0].LineEpoch++
			case "timeout":
				now = now.Add(21 * time.Minute)
			case "offline":
				f.devices[0].Online = false
			case "operator":
				if !f.change("rollout_pause", rolloutChange{Revision: 1}) {
					t.Fatal("pause")
				}
			case "release":
				f.source.(*fakeRolloutSource).digest = "b"
			case "reboot":
				p := f.snapshot()
				p.Stage = "submit"
				if !f.save(p) {
					t.Fatal("save")
				}
				f.load()
			}
			for i := 0; i <= 10; i++ {
				if cause == "stale" {
					f.tick(t.Context(), now.Add(time.Duration(i)*15*time.Second))
				} else {
					f.sample(t, now.Add(time.Duration(i)*15*time.Second))
				}
			}
			if len(f.started) > 1 || ((cause == "busy" || cause == "space") && len(f.started) != 0) {
				t.Fatal(cause, f.started)
			}
			if cause != "stale" && cause != "offline" && cause != "busy" && f.snapshot().Stage != "paused" {
				t.Fatal(f.snapshot())
			}
		})
	}
}
func TestRolloutSkipsCurrentAndHonoursStopDuringPreview(t *testing.T) {
	f := scenario(t)
	f.devices[0].Resources.Version = 227
	send := f.send
	f.send = func(c context.Context, id string, b []byte, m string, x rustsimbt.UpdateTarget) (rustsimlan.UpdateReceipt, error) {
		if id != "B" {
			t.Fatal("did not skip current")
		}
		r, e := send(c, id, b, m, x)
		if e == nil && !f.change("rollout_pause", rolloutChange{Revision: 1}) {
			t.Fatal("pause refused")
		}
		return r, e
	}
	f.sample(t, time.Now())
	if len(f.started) > 0 || f.snapshot().Stage != "paused" {
		t.Fatal("pause ignored")
	}
}

func TestRolloutSelectionAndPersistence(t *testing.T) {
	f := scenario(t)
	if f.change("rollout_save", rolloutChange{Revision: 1, IDs: []string{"A", "A"}}) || f.change("rollout_save", rolloutChange{Revision: 0}) {
		t.Fatal("invalid change")
	}
	if !f.change("rollout_save", rolloutChange{Revision: 1, IDs: []string{"D", "B"}}) {
		t.Fatal("save")
	}
	f.load()
	f.sample(t, time.Now())
	if !slices.Equal(f.started, []string{"D"}) {
		t.Fatal(f.started)
	}
	f.load()
	f.sample(t, time.Now())
	if !slices.Equal(f.started, []string{"D"}) {
		t.Fatal("restart resubmitted")
	}
}

func TestRolloutHoldsOnHealthEvidence(t *testing.T) {
	for _, reason := range []string{"boot_fault", "disk_risk", "recovery_paused", "stale_link"} {
		t.Run(reason, func(t *testing.T) {
			f := scenario(t)
			f.devices[0].Diagnostics.Alerts = []string{reason}
			start := time.Now()
			f.sample(t, start)
			if len(f.started) != 0 || f.snapshot().Reason != "system_health" {
				t.Fatal("unsafe pilot", f.snapshot())
			}
			f.devices[0].Diagnostics.Alerts = []string{"slow_stop"}
			pending := f.snapshot()
			if pending.Next <= start.Unix() {
				t.Fatal("missing retry time")
			}
			// Make the retry due without dating the device sample in the future.
			pending.Next = 0
			f.save(pending)
			f.sample(t, time.Now())
			if !slices.Equal(f.started, []string{"A"}) {
				t.Fatal("did not resume", f.snapshot())
			}
		})
	}
}
