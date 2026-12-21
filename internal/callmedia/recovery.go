package callmedia

import (
	"errors"
	"log/slog"
	"sync"
	"time"
)

var (
	// ErrRecoveryCallEnded indicates the original call is no longer active.
	ErrRecoveryCallEnded = errors.New("call has ended")
	// ErrRecoveryLeaseLost indicates the caller no longer owns the call lease.
	ErrRecoveryLeaseLost = errors.New("call lease lost")
	// ErrRecoverySIMChanged indicates the device identity or SIM epoch changed.
	ErrRecoverySIMChanged = errors.New("device or SIM epoch changed")
	// ErrRecoveryStaleAttempt indicates a superseded or late recovery attempt.
	ErrRecoveryStaleAttempt = errors.New("stale media recovery attempt")
)

// RecoveryTrigger names the path that triggered a media recovery attempt.
type RecoveryTrigger string

const (
	TriggerForeground RecoveryTrigger = "foreground"
	TriggerWebRTC     RecoveryTrigger = "webrtc"
	TriggerPCM        RecoveryTrigger = "pcm"
	TriggerManual     RecoveryTrigger = "manual"
)

// RecoveryRequest captures the invariants checked before rebuilding media.
type RecoveryRequest struct {
	CallID           string
	HolderID         string
	OwnerToken       string
	Trigger          RecoveryTrigger
	Attempt          uint64
	CallActive       bool
	LeaseValid       bool
	DeviceID         string
	ExpectedDeviceID string
	SIMEpoch         uint64
	ExpectedSIMEpoch uint64
}

// RecoveryDiagnostic contains strictly sanitized operational telemetry.
// It deliberately excludes phone numbers, device keys, tokens, and SDP blobs.
type RecoveryDiagnostic struct {
	CallID     string          `json:"call_id"`
	Trigger    RecoveryTrigger `json:"trigger"`
	Attempt    uint64          `json:"attempt"`
	Outcome    string          `json:"outcome"`
	Stage      string          `json:"stage,omitempty"`
	DurationMS int64           `json:"duration_ms"`
	At         time.Time       `json:"at"`
}

type recoveryRecord struct {
	latestAttempt     uint64
	ended             bool
	answered          bool
	recordingStarted  bool
	activeStreamToken string
	deviceID          string
	simEpoch          uint64
	diagnostics       []RecoveryDiagnostic
}

// RecoveryGuard enforces single-stream idempotent call media recovery across
// browser refreshes, WebRTC drops, and transient NAS-to-stick PCM disconnects.
type RecoveryGuard struct {
	mu    sync.Mutex
	calls map[string]*recoveryRecord
}

func NewRecoveryGuard() *RecoveryGuard {
	return &RecoveryGuard{calls: make(map[string]*recoveryRecord)}
}

func (g *RecoveryGuard) recordLocked(callID string) *recoveryRecord {
	rec := g.calls[callID]
	if rec == nil {
		rec = &recoveryRecord{}
		g.calls[callID] = rec
	}
	return rec
}

// MarkAnswered records that the call was answered once; recovery must never
// trigger a second answer operation.
func (g *RecoveryGuard) MarkAnswered(callID, deviceID string, simEpoch uint64) (first bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	rec := g.recordLocked(callID)
	if rec.answered {
		return false
	}
	rec.answered = true
	if rec.deviceID == "" {
		rec.deviceID = deviceID
	}
	if rec.simEpoch == 0 {
		rec.simEpoch = simEpoch
	}
	return true
}

// EnsureRecordingOnce ensures at most one recording is initiated per call ID.
func (g *RecoveryGuard) EnsureRecordingOnce(callID string) (shouldStart bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	rec := g.recordLocked(callID)
	if rec.recordingStarted || rec.ended {
		return false
	}
	rec.recordingStarted = true
	return true
}

// MarkEnded fences any in-flight or future recovery attempts for callID.
func (g *RecoveryGuard) MarkEnded(callID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	rec := g.recordLocked(callID)
	rec.ended = true
	rec.activeStreamToken = ""
}

// Authorize checks all recovery invariants and atomically advances the attempt
// fence so late responses from older attempts are rejected.
func (g *RecoveryGuard) Authorize(req RecoveryRequest) (RecoveryDiagnostic, error) {
	start := time.Now()
	trigger := req.Trigger
	if trigger == "" {
		trigger = TriggerManual
	}
	diag := RecoveryDiagnostic{
		CallID:  req.CallID,
		Trigger: trigger,
		Attempt: req.Attempt,
		At:      start.UTC(),
	}

	fail := func(stage string, err error) (RecoveryDiagnostic, error) {
		diag.Outcome = "failed"
		diag.Stage = stage
		diag.DurationMS = time.Since(start).Milliseconds()
		g.appendDiagnostic(req.CallID, diag)
		slog.Warn("call media recovery rejected",
			"component", "media",
			"call_id", req.CallID,
			"trigger", string(trigger),
			"attempt", req.Attempt,
			"stage", stage,
			"duration_ms", diag.DurationMS,
			"outcome", diag.Outcome,
		)
		return diag, err
	}

	if req.CallID == "" {
		return fail("validate_request", ErrInvalidArgument)
	}

	g.mu.Lock()
	rec := g.recordLocked(req.CallID)
	ended := rec.ended
	expectedDevice := req.ExpectedDeviceID
	if expectedDevice == "" {
		expectedDevice = rec.deviceID
	}
	expectedEpoch := req.ExpectedSIMEpoch
	if expectedEpoch == 0 {
		expectedEpoch = rec.simEpoch
	}
	latest := rec.latestAttempt
	g.mu.Unlock()

	if !req.CallActive || ended {
		return fail("call_state", ErrRecoveryCallEnded)
	}
	if !req.LeaseValid || req.HolderID == "" {
		return fail("call_lease", ErrRecoveryLeaseLost)
	}
	if (expectedDevice != "" && req.DeviceID != expectedDevice) ||
		(expectedEpoch != 0 && req.SIMEpoch != expectedEpoch) {
		return fail("sim_epoch", ErrRecoverySIMChanged)
	}
	if req.Attempt > 0 && req.Attempt < latest {
		return fail("attempt_fence", ErrRecoveryStaleAttempt)
	}

	g.mu.Lock()
	if rec.ended {
		g.mu.Unlock()
		return fail("call_state", ErrRecoveryCallEnded)
	}
	if req.Attempt > 0 {
		if req.Attempt < rec.latestAttempt {
			g.mu.Unlock()
			return fail("attempt_fence", ErrRecoveryStaleAttempt)
		}
		rec.latestAttempt = req.Attempt
	} else {
		rec.latestAttempt++
		diag.Attempt = rec.latestAttempt
	}
	if rec.deviceID == "" {
		rec.deviceID = req.DeviceID
	}
	if rec.simEpoch == 0 {
		rec.simEpoch = req.SIMEpoch
	}
	// Replace any previous stream slot so no duplicate audio stream remains.
	rec.activeStreamToken = req.OwnerToken
	g.mu.Unlock()

	diag.Outcome = "recovered"
	diag.Stage = "media_authorized"
	diag.DurationMS = time.Since(start).Milliseconds()
	g.appendDiagnostic(req.CallID, diag)
	slog.Info("call media recovery authorized",
		"component", "media",
		"call_id", req.CallID,
		"trigger", string(trigger),
		"attempt", diag.Attempt,
		"stage", diag.Stage,
		"duration_ms", diag.DurationMS,
		"outcome", diag.Outcome,
	)
	return diag, nil
}

// CommitResponse verifies a late media answer/offer is still current before
// applying it.
func (g *RecoveryGuard) CommitResponse(callID string, attempt uint64, ownerToken string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	rec := g.calls[callID]
	if rec == nil || rec.ended {
		return ErrRecoveryCallEnded
	}
	if attempt > 0 && attempt < rec.latestAttempt {
		return ErrRecoveryStaleAttempt
	}
	if rec.activeStreamToken != "" && ownerToken != rec.activeStreamToken {
		return ErrRecoveryStaleAttempt
	}
	return nil
}

func (g *RecoveryGuard) appendDiagnostic(callID string, diag RecoveryDiagnostic) {
	g.mu.Lock()
	defer g.mu.Unlock()
	rec := g.recordLocked(callID)
	rec.diagnostics = append(rec.diagnostics, diag)
	if len(rec.diagnostics) > 32 {
		rec.diagnostics = rec.diagnostics[len(rec.diagnostics)-32:]
	}
}

// Diagnostics returns a copy of sanitized recovery diagnostics for callID.
func (g *RecoveryGuard) Diagnostics(callID string) []RecoveryDiagnostic {
	g.mu.Lock()
	defer g.mu.Unlock()
	rec := g.calls[callID]
	if rec == nil {
		return nil
	}
	out := make([]RecoveryDiagnostic, len(rec.diagnostics))
	copy(out, rec.diagnostics)
	return out
}
