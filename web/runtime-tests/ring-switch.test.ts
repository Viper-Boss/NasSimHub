import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import type { CallSession } from '../src/api/types'
import {
  setRingtoneEnabled, setWaitingSound, shutdownBrowserSounds, syncCallSounds
} from '../src/state/browserSounds'

const { route } = vi.hoisted(() => ({ route: vi.fn() }))
vi.mock('../src/state/audio', () => ({
  applySelectedAudioOutput: route,
  cancelSelectedAudioOutputApplication: vi.fn(),
  audioState: { ringAlertsVolume: 80, callVolume: 65 }
}))

function ring(id: string, direction: CallSession['direction'] = 'incoming'): CallSession {
  return {
    id, direction, line_id: 'line-' + id, remote_number: '',
    phase: 'ringing', media_available: false, control_state: 'available',
    created_at: '2026-12-01T00:00:00Z'
  }
}
const play = vi.fn<() => Promise<void>>()
const pause = vi.fn<() => void>()
beforeEach(() => {
  route.mockReset().mockResolvedValue(true)
  play.mockReset().mockResolvedValue(undefined)
  pause.mockReset()
  vi.spyOn(HTMLMediaElement.prototype, 'play').mockImplementation(play)
  vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(pause)
  vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(() => {})
  setRingtoneEnabled(true)
  setWaitingSound(true)
})
afterEach(() => {
  shutdownBrowserSounds()
  vi.restoreAllMocks()
  localStorage.clear()
})

it('stops a live ringtone immediately and can re-enable for the same caller', async () => {
  syncCallSounds(ring('a'))
  await flushPromises()
  expect(play).toHaveBeenCalledTimes(1)
  setRingtoneEnabled(false)
  expect(pause).toHaveBeenCalledTimes(1)
  setRingtoneEnabled(true)
  await flushPromises()
  expect(play).toHaveBeenCalledTimes(2)
})
it('stops a live outgoing waiting tone without a new call snapshot', async () => {
  syncCallSounds(ring('b', 'outgoing'))
  await flushPromises()
  setWaitingSound(false)
  expect(pause).toHaveBeenCalledTimes(1)
})
it('cannot start a stale ringtone after output selection finishes', async () => {
  let resolve!: (ok: boolean) => void
  route.mockReturnValueOnce(new Promise<boolean>(done => { resolve = done }))
  syncCallSounds(ring('a'))
  setRingtoneEnabled(false)
  resolve(true)
  await flushPromises()
  expect(play).not.toHaveBeenCalled()
})
it('a delayed first play does not pause the replacement caller', async () => {
  let resolve!: () => void
  play.mockReturnValueOnce(new Promise<void>(done => { resolve = done }))
  syncCallSounds(ring('a'))
  await flushPromises()
  syncCallSounds(ring('b'))
  await flushPromises()
  expect(play).toHaveBeenCalledTimes(2)
  expect(pause).toHaveBeenCalledTimes(1)
  resolve()
  await flushPromises()
  expect(pause).toHaveBeenCalledTimes(1)
})
