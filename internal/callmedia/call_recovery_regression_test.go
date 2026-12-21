package callmedia

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

func TestRecoveryGuardChecksAllInvariantsAndFencesStaleAttempts(t *testing.T) {
	var logBuf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logBuf, nil)))
	defer slog.SetDefault(prev)

	guard := NewRecoveryGuard()
	const (
		callID      = "call-rec-1"
		holderID    = "holder-secret-token-xyz"
		secretPhone = "+15559998888"
	)

	// Mark answered and recording started once.
	if !guard.MarkAnswered(callID, "dev-1", 10) {
		t.Fatal("first MarkAnswered should return true")
	}
	if guard.MarkAnswered(callID, "dev-1", 10) {
		t.Fatal("retry MarkAnswered must not re-answer")
	}
	if !guard.EnsureRecordingOnce(callID) {
		t.Fatal("first EnsureRecordingOnce should return true")
	}
	if guard.EnsureRecordingOnce(callID) {
		t.Fatal("recovery must not create duplicate recording")
	}

	// Valid recovery attempt 1 succeeds across WebRTC drop.
	d1, err := guard.Authorize(RecoveryRequest{
		CallID:           callID,
		HolderID:         holderID,
		OwnerToken:       "tok-1",
		Trigger:          TriggerWebRTC,
		Attempt:          1,
		CallActive:       true,
		LeaseValid:       true,
		DeviceID:         "dev-1",
		ExpectedDeviceID: "dev-1",
		SIMEpoch:         10,
		ExpectedSIMEpoch: 10,
	})
	if err != nil || d1.Outcome != "recovered" {
		t.Fatalf("attempt 1 failed: diag=%+v err=%v", d1, err)
	}

	// Newer attempt 2 supersedes attempt 1; late response from attempt 1 is rejected.
	if _, err := guard.Authorize(RecoveryRequest{
		CallID:     callID,
		HolderID:   holderID,
		OwnerToken: "tok-2",
		Trigger:    TriggerPCM,
		Attempt:    2,
		CallActive: true,
		LeaseValid: true,
		DeviceID:   "dev-1",
		SIMEpoch:   10,
	}); err != nil {
		t.Fatalf("attempt 2 failed: %v", err)
	}
	if err := guard.CommitResponse(callID, 1, "tok-1"); !errors.Is(err, ErrRecoveryStaleAttempt) {
		t.Fatalf("late response error = %v, want ErrRecoveryStaleAttempt", err)
	}
	if _, err := guard.Authorize(RecoveryRequest{
		CallID:     callID,
		HolderID:   holderID,
		OwnerToken: "tok-old",
		Trigger:    TriggerForeground,
		Attempt:    1,
		CallActive: true,
		LeaseValid: true,
		DeviceID:   "dev-1",
		SIMEpoch:   10,
	}); !errors.Is(err, ErrRecoveryStaleAttempt) {
		t.Fatalf("stale attempt error = %v, want ErrRecoveryStaleAttempt", err)
	}
	if err := guard.CommitResponse(callID, 2, "tok-2"); err != nil {
		t.Fatalf("current response unexpectedly rejected: %v", err)
	}

	// SIM swap / epoch mismatch is rejected.
	if d, err := guard.Authorize(RecoveryRequest{
		CallID:     callID,
		HolderID:   holderID,
		OwnerToken: "tok-3",
		Trigger:    TriggerForeground,
		Attempt:    3,
		CallActive: true,
		LeaseValid: true,
		DeviceID:   "dev-1",
		SIMEpoch:   11,
	}); !errors.Is(err, ErrRecoverySIMChanged) || d.Stage != "sim_epoch" {
		t.Fatalf("SIM swap got diag=%+v err=%v", d, err)
	}

	// Lease expiry / lost ownership is rejected.
	if d, err := guard.Authorize(RecoveryRequest{
		CallID:     callID,
		HolderID:   holderID,
		OwnerToken: "tok-4",
		Trigger:    TriggerForeground,
		Attempt:    4,
		CallActive: true,
		LeaseValid: false,
		DeviceID:   "dev-1",
		SIMEpoch:   10,
	}); !errors.Is(err, ErrRecoveryLeaseLost) || d.Stage != "call_lease" {
		t.Fatalf("lease lost got diag=%+v err=%v", d, err)
	}

	// Remote hangup during recovery fences both new attempts and late responses.
	guard.MarkEnded(callID)
	if d, err := guard.Authorize(RecoveryRequest{
		CallID:     callID,
		HolderID:   holderID,
		OwnerToken: "tok-5",
		Trigger:    TriggerWebRTC,
		Attempt:    5,
		CallActive: true,
		LeaseValid: true,
		DeviceID:   "dev-1",
		SIMEpoch:   10,
	}); !errors.Is(err, ErrRecoveryCallEnded) || d.Stage != "call_state" {
		t.Fatalf("ended call got diag=%+v err=%v", d, err)
	}
	if err := guard.CommitResponse(callID, 2, "tok-2"); !errors.Is(err, ErrRecoveryCallEnded) {
		t.Fatalf("late response after hangup got %v, want ErrRecoveryCallEnded", err)
	}

	// Verify sanitized diagnostics omit sensitive values and record stage/duration.
	logs := logBuf.String()
	for _, secret := range []string{holderID, "tok-1", "tok-2", secretPhone} {
		if strings.Contains(logs, secret) {
			t.Fatalf("diagnostic log leaked sensitive value %q: %s", secret, logs)
		}
	}
	diags := guard.Diagnostics(callID)
	if len(diags) < 5 {
		t.Fatalf("expected recorded diagnostics, got %d", len(diags))
	}
	raw, _ := json.Marshal(diags)
	if !strings.Contains(string(raw), "duration_ms") || !strings.Contains(string(raw), "sim_epoch") {
		t.Fatalf("diagnostics missing expected fields: %s", raw)
	}
}
