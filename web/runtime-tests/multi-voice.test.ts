import { afterEach, expect, it, vi } from 'vitest'
import { syncCallSounds } from '../src/state/browserSounds'
import { canRecoverCallMedia, retryCallMedia } from '../src/state/callMedia'
import { gateway } from '../src/api/client'
import type { CallSession } from '../src/api/types'
import {
  acceptRuntimeActiveCalls, answerCall, callState, hangupCall, initializeCallRuntime,
  rejectCall, requestActiveCallRefresh, retryActiveCallMedia, showActiveCallForLine, shutdownCallRuntime
} from '../src/state/call'

vi.mock('../src/state/callMedia', () => ({
  shutdownCallMedia: vi.fn(), syncCallMedia: vi.fn(), retryCallMedia: vi.fn(),
  markCallMediaEnded: vi.fn(), canRecoverCallMedia: vi.fn(() => false)
}))
vi.mock('../src/state/hubLayout', () => ({ allowAlert: (number: string) => number !== 'quiet' }))
vi.mock('../src/state/browserSounds', () => ({ syncCallSounds: vi.fn() }))
vi.mock('../src/state/recording', () => ({
  syncCallRecording: vi.fn(), preferredCallRecording: () => false
}))

function ring(n: number): CallSession {
  return {
    id: 'test-call-' + n, line_id: 'test-line-' + n, direction: 'incoming',
    phase: 'ringing', control_state: 'available', remote_number: '',
    media_available: false, created_at: '2026-01-01T00:00:00Z'
  }
}
async function start(calls: CallSession[]) {
  vi.spyOn(gateway, 'getActiveCallSnapshot').mockResolvedValue({ calls, reservations: [] })
  vi.spyOn(gateway, 'renewCallLease').mockImplementation(async id => ({
    call_id: id, expires_at: '2026-01-01T00:01:00Z'
  }))
  initializeCallRuntime()
  await requestActiveCallRefresh()
}
afterEach(() => {
  shutdownCallRuntime()
  vi.restoreAllMocks()
})

it('retains the chosen incoming session across reordered four-line events and heartbeat reads', async () => {
  const second = ring(2)
  const calls = [ring(1), second, ring(3), ring(4)]
  await start(calls)
  expect(showActiveCallForLine(second.line_id, second.id)).toBe(true)
  acceptRuntimeActiveCalls({ calls: [...calls].reverse(), reservations: [] })
  expect(callState.session?.id).toBe(second.id)
  await requestActiveCallRefresh()
  expect(callState.session?.id).toBe(second.id)
  const act = vi.spyOn(gateway, 'callAction').mockResolvedValue(undefined)
  await rejectCall(second.id)
  expect(act).toHaveBeenCalledWith(second.id, 'reject', undefined)
})

it('does not retarget obsolete controls or notifications when a line is reused', async () => {
  const first = ring(1)
  const next = { ...first, id: 'other-call' }
  await start([first])
  acceptRuntimeActiveCalls({ calls: [next], reservations: [] })
  expect(showActiveCallForLine(first.line_id, first.id)).toBe(false)
  const act = vi.spyOn(gateway, 'callAction').mockResolvedValue(undefined)
  await answerCall(first.id)
  await rejectCall(first.id)
  acceptRuntimeActiveCalls({ calls: [{ ...next, control_state: 'owned', phase: 'active' }, ring(3)], reservations: [] })
  expect(showActiveCallForLine(ring(3).line_id, ring(3).id)).toBe(false)
  expect(callState.sessions.length).toBe(2)
  expect(callState.session?.id).toBe(next.id)
  await hangupCall(first.id)
  await answerCall(next.id)
  await rejectCall(next.id)
  expect(act).not.toHaveBeenCalled()
})

it('ignores a late answer after shutdown and blocks switching during an operation', async () => {
  const first = ring(1), second = ring(2)
  await start([first, second])
  let release!: () => void
  vi.spyOn(gateway, 'callAction').mockReturnValue(new Promise<void>(resolve => { release = resolve }))
  const pending = answerCall(first.id)
  expect(showActiveCallForLine(second.line_id, second.id)).toBe(false)
  shutdownCallRuntime()
  release()
  await pending
  expect(callState.session).toBeNull()
  expect(callState.owned).toBe(false)
  expect(gateway.renewCallLease).not.toHaveBeenCalled()
})

it('rings for an allowed second caller without switching the quiet foreground line', async () => {
  const quiet = { ...ring(1), remote_number: 'quiet' }
  const allowed = ring(2)
  await start([quiet])
  expect(syncCallSounds).toHaveBeenLastCalledWith(null)
  acceptRuntimeActiveCalls({ calls: [quiet, allowed], reservations: [] })
  expect(callState.session?.id).toBe(quiet.id)
  expect(syncCallSounds).toHaveBeenLastCalledWith(allowed)
  acceptRuntimeActiveCalls({ calls: [quiet], reservations: [] })
  expect(syncCallSounds).toHaveBeenLastCalledWith(null)
})


it('rejects a delayed media retry after lease renewal of the previous call', async () => {
  const first = {...ring(1), phase: 'active', control_state: 'owned', media_available: true} satisfies CallSession
  const second = {...ring(2), phase: 'active', control_state: 'owned', media_available: true} satisfies CallSession
  await start([first])
  let release!: (value: {call_id: string; expires_at: string}) => void
  vi.mocked(gateway.renewCallLease).mockReturnValueOnce(new Promise(resolve => { release = resolve }))
  vi.mocked(retryCallMedia).mockClear()
  const retry = retryActiveCallMedia(first)
  acceptRuntimeActiveCalls({ calls: [second], reservations: [] })
  release({ call_id: first.id, expires_at: '2026-01-01T00:01:00Z' })
  await retry
  expect(retryCallMedia).not.toHaveBeenCalled()
})

it('foreground recovery refreshes server authority before retrying a locally cached session', async () => {
  const first = {...ring(1), phase: 'active', control_state: 'owned', media_available: true} satisfies CallSession
  await start([first])
  vi.mocked(gateway.getActiveCallSnapshot).mockResolvedValue({ calls: [], reservations: [] })
  vi.mocked(canRecoverCallMedia).mockReturnValueOnce(true)
  vi.mocked(retryCallMedia).mockClear()
  window.dispatchEvent(new Event('online'))
  await requestActiveCallRefresh()
  await Promise.resolve()
  expect(callState.session).toBeNull()
  expect(retryCallMedia).not.toHaveBeenCalled()
})
