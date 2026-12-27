// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"errors"
	"path/filepath"
	"testing"
)

type policyTestStore struct {
	writes int
	fail   bool
}

func (*policyTestStore) Open([]byte, []byte, []byte) ([]byte, error) { return nil, ErrInvalid }
func (s *policyTestStore) Seal([]byte, []byte) ([]byte, []byte, error) {
	s.writes++
	if s.fail {
		return nil, nil, errors.New("fixture disk full")
	}
	return []byte{1}, []byte("test"), nil
}
func TestBatchPolicyNoPartialEdits(t *testing.T) {
	f, sticks, _ := buildFourStickFleet(t)
	backend := &policyTestStore{}
	f.path = filepath.Join(t.TempDir(), "test.json")
	f.secrets = backend
	before := DefaultPolicy()
	after := Policy{Calls: true, Sync: true}
	var changes []PolicyChange
	for _, s := range sticks {
		changes = append(changes, PolicyChange{s.agentID, s.epoch, &before, &after})
	}
	if f.BatchPolicy(changes, false) != nil || backend.writes != 0 {
		t.Fatal("preview wrote state")
	}
	last := f.peers[sticks[3].agentID]
	last.updating = true
	if f.BatchPolicy(changes, true) == nil {
		t.Fatal("update conflict")
	}
	last.updating = false
	changes[2].Epoch++
	if f.BatchPolicy(changes, true) == nil {
		t.Fatal("swap")
	}
	changes[2].Epoch--
	if f.BatchPolicy(append(changes, changes[0]), true) == nil || backend.writes != 0 {
		t.Fatal("duplicate accepted")
	}
	backend.fail = true
	if f.BatchPolicy(changes, true) == nil {
		t.Fatal("failed save reported success")
	}
	for _, p := range f.all() {
		if p.profile.settings() != before || len(p.profile.Backups) != 0 {
			t.Fatal("partial update")
		}
	}
	backend.fail = false
	if e := f.BatchPolicy(changes, true); e != nil || backend.writes != 2 {
		t.Fatal(e)
	}
	if f.BatchPolicy(changes, true) == nil {
		t.Fatal("stale policy")
	}
	for _, p := range f.all() {
		if p.profile.settings() != after || len(p.profile.Backups) != 1 || p.line.Capabilities.SendMessage {
			t.Fatal("missing history or late permissions")
		}
	}
}
