package callmedia

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestHandoffSourceExpiresAcrossWebReconnect(t *testing.T) {
	ctx := t.Context()
	core := &Core{owners: map[string]*mediaOwner{}}
	reconnect := func() string {
		core.owners["call"] = &mediaOwner{token: "same-browser", ctx: ctx, connected: true, session: &Session{ctx: ctx}}
		return core.WebSource("call")
	}
	old := reconnect()
	if old == "" || old != core.WebSource("call") || reconnect() == old {
		t.Fatal("source ID must identify exactly one peer")
	}
	p := &PendingHandoff{core: core, sourceToken: old}
	_, _, err := p.stage("call", "new-browser")
	assertErrorIs(t, err, ErrCallInUse)
	_, err = core.MoveToPCM("call", old, "new-phone", func(func() error) error { t.Fatal("stale invitation reached transfer"); return nil })
	assertErrorIs(t, err, ErrCallInUse)
}

func TestHandoffRequiresLivePCMAndRTP(t *testing.T) {
	ctx := context.Background()
	core, open, _ := testCore(t, testFormat(8000))
	authorizeCall(t, core, "desk")
	b := newTestBrowser(t)
	offer := testOffer("desk", b.offer(t))
	link, err := core.AttachPCM(ctx, offer.Call, "source-desk")
	if err != nil {
		t.Fatal(err)
	}
	defer link.Close()
	_, _, err = core.PrepareHandoff(ctx, offer, "another-line")
	assertErrorIs(t, err, ErrCallInUse)
	answer, pending, err := core.PrepareHandoff(ctx, offer, "source-desk")
	if err != nil {
		t.Fatal(err)
	}
	defer pending.Close()
	swap := func(commit func() error) error { return commit() }
	if moved, err := pending.Switch(swap); moved || err != nil {
		t.Fatal("premature audio switch", err)
	}
	b.applyAnswer(t, answer)
	if moved, err := pending.Switch(swap); moved || err != nil || pending.session.subscription != nil {
		t.Fatal("must wait for audio", err)
	}
	eventually(t, func() bool {
		b.send(t, []byte{0xf8, 0xff, 0xfe}, 20*time.Millisecond)
		return pending.session.events.trackSeen.Load()
	})
	denied := errors.New("denied")
	if moved, err := pending.Switch(func(func() error) error { return denied }); moved || !errors.Is(err, denied) || link.ctx.Err() != nil || pending.session.subscription != nil {
		t.Fatal("rejected transfer affected source", err)
	}
	if moved, err := pending.Switch(swap); !moved || err != nil {
		t.Fatal("transfer failed", err)
	}
	if _, err = link.WriteUplink(make([]byte, link.Format().FrameBytes())); !errors.Is(err, ErrCanceled) {
		t.Fatal("old source still allowed", err)
	}
	if moved, err := pending.Switch(swap); moved || err == nil {
		t.Fatal("duplicate transfer")
	}
	pending.Close()
	if open.opens.Load() != 1 || pending.session.ctx.Err() != nil {
		t.Fatal("endpoint reopened or call dropped")
	}
}
func TestCancelledHandoffPreservesPCM(t *testing.T) {
	core, _, _ := testCore(t, testFormat(8000))
	authorizeCall(t, core, "desk")
	offer := testOffer("desk", newTestBrowser(t).offer(t))
	link, err := core.AttachPCM(context.Background(), offer.Call, "source-desk")
	if err != nil {
		t.Fatal(err)
	}
	defer link.Close()
	_, pending, err := core.PrepareHandoff(context.Background(), offer, "source-desk")
	if err != nil {
		t.Fatal(err)
	}
	pending.Close()
	if link.ctx.Err() != nil {
		t.Fatal("source stopped")
	}
	if moved, err := pending.Switch(func(func() error) error { t.Fatal("unexpected transfer"); return nil }); moved || err == nil {
		t.Fatal("transferred after cancel")
	}
}
