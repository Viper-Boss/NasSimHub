// SPDX-License-Identifier: AGPL-3.0-only
package calllease

import (
	"errors"
	"fmt"
	"testing"

	"github.com/human-agent65535/modemdeck/internal/store"
)

func TestLocalHoldLineIsolation(t *testing.T) {
	ctx := t.Context()
	calls := &fakeCalls{calls: map[string]store.Call{}}
	m, err := newInitializedManager(calls, &fakeController{}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	owner := Owner{HolderID: "first", SubjectID: "user"}
	set := func(id, line, phase string) store.Call {
		c := store.Call{ID: id, LineID: line, Direction: "incoming", Phase: phase, MediaAvailable: true}
		calls.calls[id] = c
		return c
	}
	set("a", "sim-a", "ringing")
	if _, err := m.ClaimFor(ctx, "a", owner); err != nil {
		t.Fatal(err)
	}
	a := set("a", "sim-a", "active")
	b := set("b", "sim-b", "ringing")
	same := set("c", "sim-a", "ringing")
	projection := func(holder string) []ProjectedCall {
		p, e := m.ProjectActive([]store.Call{a, b, same}, holder)
		if e != nil {
			t.Fatal(e)
		}
		return p.Calls
	}
	p := projection(owner.HolderID)
	if !p[1].WaitingForMe || p[2].WaitingForMe || projection("other")[1].WaitingForMe {
		t.Fatal("wrong waiting notification")
	}
	success := func() error { return nil }
	if !errors.Is(m.SetHold(ctx, "a", Owner{HolderID: "other", SubjectID: "user"}, true, success), ErrNotOwner) {
		t.Fatal("another session parked call")
	}
	failed := errors.New("media failed")
	if !errors.Is(m.SetHold(ctx, "a", owner, true, func() error { return failed }), failed) {
		t.Fatal("missing transition error")
	}
	if _, err := m.ClaimFor(ctx, "b", owner); !errors.Is(err, ErrHolderBusy) {
		t.Fatalf("claim before hold: %v", err)
	}
	if err := m.SetHold(ctx, "a", owner, true, success); err != nil {
		t.Fatal(err)
	}
	p = projection(owner.HolderID)
	if !p[0].HeldByMe || projection("other")[0].HeldByMe || p[1].ControlState != ControlAvailable || p[2].ControlState != ControlOccupied {
		t.Fatal("hold did not isolate SIMs")
	}
	if _, err := m.ClaimFor(ctx, "c", owner); !errors.Is(err, ErrCallOwned) {
		t.Fatalf("same line claim: %v", err)
	}
	if _, err := m.ClaimFor(ctx, "b", owner); err != nil {
		t.Fatal(err)
	}
	set("b", "sim-b", "active")
	if !errors.Is(m.SetHold(ctx, "a", owner, false, success), ErrHolderBusy) {
		t.Fatal("second foreground call")
	}
	if err := m.SetHold(ctx, "b", owner, true, success); err != nil {
		t.Fatal(err)
	}
	if err := m.SetHold(ctx, "a", owner, false, success); err != nil {
		t.Fatal(err)
	}
	if p := projection(owner.HolderID); p[0].ControlState != ControlOwned || !p[1].HeldByMe {
		t.Fatal("switch lost held call")
	}
}

func TestSingleWinnerForEachRingingSIM(t *testing.T) {
	ctx := t.Context()
	calls := &fakeCalls{calls: map[string]store.Call{}}
	m, err := newInitializedManager(calls, &fakeController{}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b", "c", "d"} {
		calls.calls[id] = store.Call{ID: id, LineID: "line-" + id, Direction: "incoming", Phase: "ringing"}
	}
	start := make(chan struct{})
	type result struct {
		id  string
		err error
	}
	ch := make(chan result, 32)
	for id := range calls.calls {
		for i := range 8 {
			go func() {
				<-start
				_, e := m.ClaimFor(ctx, id, Owner{HolderID: fmt.Sprintf("session-%s-%d", id, i), SubjectID: "user"})
				ch <- result{id, e}
			}()
		}
	}
	close(start)
	wins := map[string]int{}
	for range 32 {
		r := <-ch
		if r.err == nil {
			wins[r.id]++
		} else if !errors.Is(r.err, ErrCallOwned) {
			t.Fatal(r.err)
		}
	}
	for id := range calls.calls {
		if wins[id] != 1 {
			t.Errorf("SIM %s winners: %d", id, wins[id])
		}
	}
}
