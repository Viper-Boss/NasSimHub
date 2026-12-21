// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

type fakeBatchAdapter struct {
	devices   []BatchDeviceState
	applied   []string
	applyErr  map[string]error
	healthSeq map[string][]BatchDeviceState
	healthIdx map[string]int
}

func (a *fakeBatchAdapter) Snapshot() []BatchDeviceState {
	out := make([]BatchDeviceState, len(a.devices))
	copy(out, a.devices)
	return out
}

func (a *fakeBatchAdapter) Apply(ctx context.Context, id, pkg string, ver uint64) error {
	a.applied = append(a.applied, id)
	if err := a.applyErr[id]; err != nil {
		return err
	}
	return nil
}

func (a *fakeBatchAdapter) CheckHealth(ctx context.Context, id string, ver uint64) (BatchDeviceState, error) {
	seq := a.healthSeq[id]
	idx := a.healthIdx[id]
	a.healthIdx[id] = idx + 1
	if idx < len(seq) {
		return seq[idx], nil
	}
	return BatchDeviceState{ID: id, Online: true, Version: ver, Healthy: true}, nil
}

func TestBatchUpgraderIdleFirstHealthGatedSerialExecution(t *testing.T) {
	adapter := &fakeBatchAdapter{
		devices: []BatchDeviceState{
			{ID: "stick-busy", Online: true, InCall: true, Version: 200},
			{ID: "stick-1", Online: true, Version: 200},
			{ID: "stick-2", Online: true, Version: 200},
		},
		applyErr:  map[string]error{},
		healthSeq: map[string][]BatchDeviceState{},
		healthIdx: map[string]int{},
	}
	u := NewBatchUpgrader(adapter, time.Millisecond, 3)
	st := u.Run(context.Background(), "pkg-204.rsh", 204)
	if st.State != "completed" {
		t.Fatalf("expected completed, got %+v", st)
	}
	if !reflect.DeepEqual(adapter.applied, []string{"stick-1", "stick-2"}) {
		t.Fatalf("unexpected apply order: %v", adapter.applied)
	}
	if !reflect.DeepEqual(st.DeferredBusy, []string{"stick-busy"}) {
		t.Fatalf("expected busy stick deferred, got %v", st.DeferredBusy)
	}
}

func TestBatchUpgraderPausesOnAllFailureModes(t *testing.T) {
	cases := []struct {
		name      string
		adapter   *fakeBatchAdapter
		wantPause BatchPauseReason
	}{
		{
			name: "upgrade_failed",
			adapter: &fakeBatchAdapter{
				devices:   []BatchDeviceState{{ID: "s1", Online: true, Version: 200}, {ID: "s2", Online: true, Version: 200}},
				applyErr:  map[string]error{"s1": errors.New("flash error")},
				healthSeq: map[string][]BatchDeviceState{},
				healthIdx: map[string]int{},
			},
			wantPause: PauseUpgradeFailed,
		},
		{
			name: "upgrade_interrupted",
			adapter: &fakeBatchAdapter{
				devices:   []BatchDeviceState{{ID: "s1", Online: true, Version: 200}, {ID: "s2", Online: true, Version: 200}},
				applyErr:  map[string]error{"s1": context.DeadlineExceeded},
				healthSeq: map[string][]BatchDeviceState{},
				healthIdx: map[string]int{},
			},
			wantPause: PauseUpgradeInterrupt,
		},
		{
			name: "device_rolled_back",
			adapter: &fakeBatchAdapter{
				devices:  []BatchDeviceState{{ID: "s1", Online: true, Version: 200}, {ID: "s2", Online: true, Version: 200}},
				applyErr: map[string]error{},
				healthSeq: map[string][]BatchDeviceState{
					"s1": {{ID: "s1", Online: true, Version: 200, Healthy: true}},
				},
				healthIdx: map[string]int{},
			},
			wantPause: PauseDeviceRolledBack,
		},
		{
			name: "target_changed",
			adapter: &fakeBatchAdapter{
				devices:   []BatchDeviceState{{ID: "s1", Online: true, Version: 200, TargetPackage: "other.rsh"}},
				applyErr:  map[string]error{},
				healthSeq: map[string][]BatchDeviceState{},
				healthIdx: map[string]int{},
			},
			wantPause: PauseTargetChanged,
		},
		{
			name: "health_check_failed",
			adapter: &fakeBatchAdapter{
				devices:  []BatchDeviceState{{ID: "s1", Online: true, Version: 200}, {ID: "s2", Online: true, Version: 200}},
				applyErr: map[string]error{},
				healthSeq: map[string][]BatchDeviceState{
					"s1": {
						{ID: "s1", Online: false, Version: 204, Healthy: false},
						{ID: "s1", Online: true, Version: 204, Healthy: false},
						{ID: "s1", Online: true, Version: 204, Healthy: false},
					},
				},
				healthIdx: map[string]int{},
			},
			wantPause: PauseHealthCheckFailed,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u := NewBatchUpgrader(tc.adapter, time.Millisecond, 3)
			st := u.Run(context.Background(), "pkg-204.rsh", 204)
			if st.State != "paused" || st.PauseReason != tc.wantPause {
				t.Fatalf("got state=%s reason=%s, want paused/%s", st.State, st.PauseReason, tc.wantPause)
			}
			// Must NOT proceed to s2 after s1 pauses.
			for _, id := range tc.adapter.applied {
				if id == "s2" {
					t.Fatalf("queue advanced to s2 after pause %s", tc.wantPause)
				}
			}
		})
	}
}
