import test from 'node:test'
import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'

import { callRecoveryCopy, formatCallRecoveryFailure } from '../src/i18n/callRecoveryMessages.ts'

test('call recovery Chinese copy exposes recovering, recovered, ended and specific failure reasons', () => {
  const copy = callRecoveryCopy('zh-CN')
  assert.equal(copy.recovering, '恢复中')
  assert.equal(copy.recovered, '已恢复')
  assert.equal(copy.ended, '通话已结束')
  assert.equal(formatCallRecoveryFailure('lease_lost', 'zh-CN'), '通话控制权已失效')
  assert.equal(formatCallRecoveryFailure('sim_changed', 'zh-CN'), 'SIM 卡已更换')
  assert.equal(formatCallRecoveryFailure('pcm_disconnected', 'zh-CN'), '设备音频连接中断')
  assert.equal(formatCallRecoveryFailure('rebuild_failed', 'zh-CN'), '音频通道重建失败')
  assert.equal(formatCallRecoveryFailure('call_ended', 'zh-CN'), '通话已结束')
})

test('callMedia and call state wire foreground resume, WebRTC drop, PCM drop, stale attempt fencing, and sanitized diagnostics', async () => {
  const callMediaSrc = await readFile(new URL('../src/state/callMedia.ts', import.meta.url), 'utf8')
  const callSrc = await readFile(new URL('../src/state/call.ts', import.meta.url), 'utf8')
  const surfaceSrc = await readFile(new URL('../src/components/CallSurface.vue', import.meta.url), 'utf8')

  // Monotonic attempt fence prevents late media responses from overwriting newer attempts.
  assert.match(callMediaSrc, /recoveryAttemptSeq/)
  assert.match(callMediaSrc, /attempt !== recoveryAttemptSeq/)
  // Sanitized diagnostics contain trigger, attempt, outcome, stage, durationMs.
  assert.match(callMediaSrc, /recordRecoveryDiagnostic/)
  assert.match(callMediaSrc, /durationMs/)
  // 404/410 ends call cleanly; 409 reports lease_lost.
  assert.match(callMediaSrc, /error\.status === 404 \|\| error\.status === 410/)
  assert.match(callMediaSrc, /markCallMediaEnded\(\)/)
  assert.match(callMediaSrc, /markCallMediaRecoveryFailed\('lease_lost'/)
  // Foreground resume triggers safe media recovery when active call had dropped.
  assert.match(callSrc, /beginCallMediaRecovery\('foreground'\)/)
  assert.match(callSrc, /markCallMediaRecoveryFailed\('sim_changed'/)
  assert.match(callSrc, /clearForegroundSession\(true\)/)
  // UI renders recovery messages.
  assert.match(surfaceSrc, /callMediaState\.recoveryMessage/)
})
