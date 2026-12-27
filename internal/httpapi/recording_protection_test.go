// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"net/http"
	"testing"
)

func TestPreflightProtectedCallBatch(t *testing.T) {
	h := newAdvHarness(t)
	h.seedHistory()
	fake := &fakeRecordingService{}
	h.api.recordings = fake
	admin, member := h.admin(), h.aliceClient()
	const records = "/api/v1/recordings/batch"
	const calls = "/api/v1/calls/batch"
	const protect = `{"action":"protect","recordings":[{"call_id":"adv-call-alpha","id":"adv-call-alpha-rec"}]}`
	const unprotect = `{"action":"unprotect","recordings":[{"call_id":"adv-call-alpha","id":"adv-call-alpha-rec"}]}`
	const remove = `{"action":"delete","ids":["adv-call-beta","adv-call-alpha"]}`
	advRequireStatus(t, admin.send(http.MethodPatch, records, protect), 204, "")
	advRequireStatus(t, member.send(http.MethodPatch, records, unprotect), 403, "admin_required")
	advRequireStatus(t, admin.send(http.MethodPatch, calls, remove), 409, "recording_protected")
	advRequireStatus(t, admin.send(http.MethodDelete, "/api/v1/calls/adv-call-alpha", ""), 409, "recording_protected")
	if len(fake.deleteCallIDs) > 0 {
		t.Fatal("another call was deleted before protection was checked")
	}
	advRequireStatus(t, admin.send(http.MethodPatch, records, unprotect), 204, "")
	advRequireStatus(t, admin.send(http.MethodPatch, calls, remove), 204, "")
	if len(fake.deleteCallIDs) != 2 {
		t.Fatal("unlocked calls not deleted")
	}
}
