import test from 'node:test'
import assert from 'node:assert/strict'
import { callRecoveryCopy, formatCallRecoveryFailure } from '../src/i18n/callRecoveryMessages.ts'

test('call recovery labels respect selected locale', () => {
  assert.equal(callRecoveryCopy('zh-CN').recovering, '恢复中')
  assert.equal(callRecoveryCopy('zh-CN').recovered, '已恢复')
  assert.equal(callRecoveryCopy('en-US').recovering, 'Recovering')
  assert.equal(formatCallRecoveryFailure('lease_lost', 'zh-CN'), '通话控制权已失效')
  assert.equal(formatCallRecoveryFailure('rebuild_failed', 'en-US'), 'Failed to rebuild audio channel')
})
