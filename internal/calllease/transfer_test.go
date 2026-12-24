package calllease

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/store"
)

func newTransferTest(t *testing.T) (*Manager, *fakeCalls) {
	t.Helper()
	calls := &fakeCalls{calls: map[string]store.Call{}}
	m, err := newInitializedManager(calls, &fakeController{}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.ReserveOutgoing(t.Context(), "dial", "line", "sip"); err != nil {
		t.Fatal(err)
	}
	calls.calls["call"] = store.Call{ID: "call", LineID: "line", Phase: "active", MediaAvailable: true}
	if _, err := m.ActivateOutgoing(t.Context(), "dial", "call", "sip"); err != nil {
		t.Fatal(err)
	}
	return m, calls
}

func TestTransferPreservesOwnershipOnFailure(t *testing.T) {
	m, calls := newTransferTest(t)
	client := Owner{HolderID: "client", SubjectID: "user"}
	ctx := t.Context()
	unexpected := func() error { t.Fatal("unexpected media commit"); return nil }
	for _, change := range []func(*store.Call){
		func(call *store.Call) { call.Phase = "ringing" },
		func(call *store.Call) { call.Phase = "ending" },
		func(call *store.Call) { call.LineID = "wrong" },
		func(call *store.Call) { call.MediaAvailable = false },
	} {
		saved := calls.calls["call"]
		call := saved
		change(&call)
		calls.calls["call"] = call
		if err := m.Transfer(ctx, "call", "sip", client, unexpected); !errors.Is(err, ErrCallNotActive) {
			t.Fatal(err)
		}
		calls.calls["call"] = saved
	}
	if err := m.Transfer(ctx, "call", "other", client, unexpected); !errors.Is(err, ErrNotOwner) {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := m.Transfer(cancelled, "call", "sip", client, unexpected); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	failed := errors.New("media failed")
	if err := m.Transfer(ctx, "call", "sip", client, func() error { return failed }); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	if _, err := m.ReserveOutgoingFor(ctx, "other", "line-b", client); err != nil {
		t.Fatal(err)
	}
	if err := m.Transfer(ctx, "call", "sip", client, unexpected); !errors.Is(err, ErrHolderBusy) {
		t.Fatal(err)
	}
	if err := m.Require(ctx, "call", "sip"); err != nil {
		t.Fatal(err)
	}
	if err := m.Require(ctx, "call", "client"); !errors.Is(err, ErrNotOwner) {
		t.Fatal(err)
	}
	if _, err := m.RevokeHolder("sip"); err != nil {
		t.Fatal(err)
	}
	if err := m.Transfer(ctx, "call", "sip", client, unexpected); !errors.Is(err, ErrCallNotActive) {
		t.Fatal(err)
	}
}

func TestTransferExpiredLease(t *testing.T) {
	m, _ := newTransferTest(t)
	m.now = func() time.Time { return time.Now().Add(time.Hour) }
	err := m.Transfer(t.Context(), "call", "sip", Owner{HolderID: "client", SubjectID: "user"}, func() error {
		t.Fatal("expired lease accepted")
		return nil
	})
	if !errors.Is(err, ErrCallNotActive) {
		t.Fatal(err)
	}
}

func TestTransferOneWinnerKeepsConnectedCall(t *testing.T) {
	m, _ := newTransferTest(t)
	ctx := t.Context()
	m.MediaConnected("call")
	m.now = func() time.Time { return time.Now().Add(time.Hour) }
	var wg sync.WaitGroup
	results := make(chan error, 2)
	committed := make(chan string, 2)
	for _, holder := range []string{"phone", "web"} {
		wg.Go(func() {
			results <- m.Transfer(ctx, "call", "sip", Owner{HolderID: holder, SubjectID: "user"}, func() error {
				committed <- holder
				return nil
			})
		})
	}
	wg.Wait()
	first, second := <-results, <-results
	if len(committed) != 1 || (first == nil) == (second == nil) || !errors.Is(errors.Join(first, second), ErrNotOwner) {
		t.Fatal(first, second)
	}
	if err := m.Require(ctx, "call", <-committed); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Renew(ctx, "call", "sip"); !errors.Is(err, ErrNotOwner) {
		t.Fatal(err)
	}
	if ended, err := m.RevokeSubject("sip"); err != nil || len(ended) != 0 {
		t.Fatal(ended, err)
	}
	if ended, err := m.RevokeSubject("user"); err != nil || len(ended) != 1 || ended[0] != "call" {
		t.Fatal(ended, err)
	}
}
