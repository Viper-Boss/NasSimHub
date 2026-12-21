// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"context"
	"errors"
	"sync"
	"time"
)

// BatchPauseReason identifies why a staged upgrade queue paused automatically.
type BatchPauseReason string

const (
	PauseNone              BatchPauseReason = ""
	PauseUpgradeFailed     BatchPauseReason = "upgrade_failed"
	PauseUpgradeInterrupt  BatchPauseReason = "upgrade_interrupted"
	PauseDeviceRolledBack  BatchPauseReason = "device_rolled_back"
	PauseTargetChanged     BatchPauseReason = "target_changed"
	PauseHealthCheckFailed BatchPauseReason = "health_check_failed"
)

// BatchDeviceState describes a stick's state in the staged upgrade queue.
type BatchDeviceState struct {
	ID            string `json:"id"`
	Online        bool   `json:"online"`
	InCall        bool   `json:"in_call"`
	OwnedCall     bool   `json:"owned_call"`
	Updating      bool   `json:"updating"`
	Version       uint64 `json:"version"`
	LineEpoch     uint64 `json:"line_epoch"`
	Healthy       bool   `json:"healthy"`
	TargetPackage string `json:"target_package,omitempty"`
}

// BatchStatus reports the serial canary batch upgrade queue state.
type BatchStatus struct {
	State          string           `json:"state"` // idle, running, paused, completed
	TargetPackage  string           `json:"target_package"`
	TargetVersion  uint64           `json:"target_version"`
	CurrentDevice  string           `json:"current_device,omitempty"`
	PauseReason    BatchPauseReason `json:"pause_reason,omitempty"`
	PauseMessage   string           `json:"pause_message,omitempty"`
	Completed      []string         `json:"completed"`
	DeferredBusy   []string         `json:"deferred_busy"`
	Pending        []string         `json:"pending"`
	HealthAttempts int              `json:"health_attempts"`
}

// BatchAdapter isolates device inspection and single-stick update execution.
type BatchAdapter interface {
	Snapshot() []BatchDeviceState
	Apply(ctx context.Context, deviceID, targetPackage string, targetVersion uint64) error
	CheckHealth(ctx context.Context, deviceID string, targetVersion uint64) (BatchDeviceState, error)
}

// BatchUpgrader executes serial, idle-first, health-gated stick upgrades.
type BatchUpgrader struct {
	mu           sync.Mutex
	adapter      BatchAdapter
	pollInterval time.Duration
	maxChecks    int
	status       BatchStatus
}

func NewBatchUpgrader(adapter BatchAdapter, pollInterval time.Duration, maxChecks int) *BatchUpgrader {
	if pollInterval <= 0 {
		pollInterval = 250 * time.Millisecond
	}
	if maxChecks <= 0 {
		maxChecks = 5
	}
	return &BatchUpgrader{
		adapter:      adapter,
		pollInterval: pollInterval,
		maxChecks:    maxChecks,
		status:       BatchStatus{State: "idle", Completed: []string{}, DeferredBusy: []string{}, Pending: []string{}},
	}
}

func (u *BatchUpgrader) Status() BatchStatus {
	u.mu.Lock()
	defer u.mu.Unlock()
	out := u.status
	out.Completed = append([]string{}, u.status.Completed...)
	out.DeferredBusy = append([]string{}, u.status.DeferredBusy...)
	out.Pending = append([]string{}, u.status.Pending...)
	return out
}

func (u *BatchUpgrader) pause(deviceID string, reason BatchPauseReason, message string) BatchStatus {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.status.State = "paused"
	u.status.CurrentDevice = deviceID
	u.status.PauseReason = reason
	u.status.PauseMessage = message
	out := u.status
	out.Completed = append([]string{}, u.status.Completed...)
	out.DeferredBusy = append([]string{}, u.status.DeferredBusy...)
	out.Pending = append([]string{}, u.status.Pending...)
	return out
}

// Run picks one idle stick at a time, applies targetPackage, waits for the new
// version to pass health checks, and pauses immediately on failure, interruption,
// rollback, target change, or failed health check.
func (u *BatchUpgrader) Run(ctx context.Context, targetPackage string, targetVersion uint64) BatchStatus {
	devices := u.adapter.Snapshot()
	var idle, busy []BatchDeviceState
	for _, d := range devices {
		if d.Online && !d.InCall && !d.OwnedCall && !d.Updating {
			idle = append(idle, d)
		} else {
			busy = append(busy, d)
		}
	}

	u.mu.Lock()
	u.status = BatchStatus{
		State:         "running",
		TargetPackage: targetPackage,
		TargetVersion: targetVersion,
		Completed:     []string{},
		DeferredBusy:  make([]string, 0, len(busy)),
		Pending:       make([]string, 0, len(idle)),
	}
	for _, d := range busy {
		u.status.DeferredBusy = append(u.status.DeferredBusy, d.ID)
	}
	for _, d := range idle {
		u.status.Pending = append(u.status.Pending, d.ID)
	}
	u.mu.Unlock()

	for idx, dev := range idle {
		if err := ctx.Err(); err != nil {
			return u.pause(dev.ID, PauseUpgradeInterrupt, "升级被中断，队列已暂停")
		}
		if dev.TargetPackage != "" && dev.TargetPackage != targetPackage {
			return u.pause(dev.ID, PauseTargetChanged, "目标版本或签名包已变更，队列已暂停")
		}

		// Re-check target hasn't drifted before touching the next stick.
		u.mu.Lock()
		u.status.CurrentDevice = dev.ID
		u.status.Pending = make([]string, 0, len(idle)-idx)
		for _, rem := range idle[idx:] {
			u.status.Pending = append(u.status.Pending, rem.ID)
		}
		changed := u.status.TargetPackage != targetPackage || u.status.TargetVersion != targetVersion
		u.mu.Unlock()
		if changed {
			return u.pause(dev.ID, PauseTargetChanged, "目标版本或签名包已变更，队列已暂停")
		}

		previousVersion := dev.Version
		if err := u.adapter.Apply(ctx, dev.ID, targetPackage, targetVersion); err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return u.pause(dev.ID, PauseUpgradeInterrupt, "升级传输中断，队列已暂停")
			}
			return u.pause(dev.ID, PauseUpgradeFailed, "设备升级失败，队列已暂停")
		}

		// Health-check gate: must boot on targetVersion AND report healthy before advancing.
		healthy := false
		for attempt := 1; attempt <= u.maxChecks; attempt++ {
			if err := ctx.Err(); err != nil {
				return u.pause(dev.ID, PauseUpgradeInterrupt, "健康检查期间被中断，队列已暂停")
			}
			u.mu.Lock()
			u.status.HealthAttempts = attempt
			u.mu.Unlock()

			state, err := u.adapter.CheckHealth(ctx, dev.ID, targetVersion)
			if err == nil && state.Online {
				if state.TargetPackage != "" && state.TargetPackage != targetPackage {
					return u.pause(dev.ID, PauseTargetChanged, "设备目标包已变更，队列已暂停")
				}
				if previousVersion > 0 && state.Version == previousVersion && state.Version != targetVersion {
					return u.pause(dev.ID, PauseDeviceRolledBack, "检测到设备已回退至旧版本，队列已暂停")
				}
				if state.Version == targetVersion && state.Healthy {
					healthy = true
					break
				}
			}
			if attempt < u.maxChecks {
				select {
				case <-ctx.Done():
					return u.pause(dev.ID, PauseUpgradeInterrupt, "健康检查期间被中断，队列已暂停")
				case <-time.After(u.pollInterval):
				}
			}
		}
		if !healthy {
			return u.pause(dev.ID, PauseHealthCheckFailed, "新版本健康检查未通过，队列已暂停")
		}

		u.mu.Lock()
		u.status.Completed = append(u.status.Completed, dev.ID)
		u.status.CurrentDevice = ""
		u.status.Pending = make([]string, 0, len(idle)-idx-1)
		for _, rem := range idle[idx+1:] {
			u.status.Pending = append(u.status.Pending, rem.ID)
		}
		u.mu.Unlock()
	}

	u.mu.Lock()
	u.status.State = "completed"
	u.status.CurrentDevice = ""
	u.status.Pending = []string{}
	out := u.status
	out.Completed = append([]string{}, u.status.Completed...)
	out.DeferredBusy = append([]string{}, u.status.DeferredBusy...)
	u.mu.Unlock()
	return out
}
