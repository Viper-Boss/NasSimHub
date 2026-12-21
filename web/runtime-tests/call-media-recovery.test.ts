import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError, type CallSession } from '../src/api/types'
import { gateway } from '../src/api/client'
import { callMediaState, shutdownCallMedia, syncCallMedia } from '../src/state/callMedia'

vi.mock('../src/api/client', () => ({
  fixtureCallMediaPreview: false,
  gateway: {
    getCallMediaICEConfiguration: vi.fn(),
    exchangeCallMedia: vi.fn(),
    releaseCallMedia: vi.fn()
  }
}))
vi.mock('../src/state/quality', () => ({ observeQuality: () => () => undefined }))

function track() { return { enabled: true, stop: vi.fn(), label: 'fixture microphone' } }
function stream() {
  const t = track()
  return { getTracks: () => [t], getAudioTracks: () => [t] }
}
function audioNode() {
  return {
    connect: vi.fn(() => audioNode()), disconnect: vi.fn(),
    gain: { value: 1 }, threshold: { value: 0 }, knee: { value: 0 },
    ratio: { value: 0 }, attack: { value: 0 }, release: { value: 0 },
    fftSize: 1024, stream: stream(), getFloatTimeDomainData: vi.fn()
  }
}
class FakeAudioContext {
  state = 'running'
  resume = async () => undefined
  close = async () => undefined
  createMediaStreamSource = audioNode
  createGain = audioNode
  createDynamicsCompressor = audioNode
  createMediaStreamDestination = audioNode
  createAnalyser = audioNode
}
class FakePeer extends EventTarget {
  static peers: FakePeer[] = []
  connectionState = 'new'
  iceGatheringState = 'complete'
  onconnectionstatechange: (() => void) | null = null
  ontrack = null
  localDescription = { type: 'offer', sdp: 'offer' }
  constructor() { super(); FakePeer.peers.push(this) }
  addTrack() {}
  async createOffer() { return this.localDescription }
  async setLocalDescription() {}
  async setRemoteDescription() { this.change('connected') }
  close() { this.change('closed') }
  change(state: string) {
    this.connectionState = state
    this.onconnectionstatechange?.()
    this.dispatchEvent(new Event('connectionstatechange'))
  }
}
function session(id: string): CallSession {
  return {
    id, line_id: 'line-' + id, direction: 'incoming', phase: 'active',
    control_state: 'owned', remote_number: '', media_available: true,
    created_at: '2026-01-01T00:00:00Z'
  }
}
function deferredAnswer() {
  let reject!: (error: Error) => void
  const promise = new Promise<string>((_, rejectPromise) => { reject = rejectPromise })
  return { promise, reject }
}
async function settle() { await vi.advanceTimersByTimeAsync(0) }

describe('production browser media recovery', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    FakePeer.peers = []
    vi.stubGlobal('RTCPeerConnection', FakePeer)
    vi.stubGlobal('AudioContext', FakeAudioContext)
    Object.defineProperty(navigator, 'locks', {
      configurable: true, value: { request: (_name: string, _opts: unknown, cb: (lock: object) => Promise<void>) => cb({}) }
    })
    Object.defineProperty(navigator, 'mediaDevices', {
      configurable: true, value: { getUserMedia: async () => stream(), enumerateDevices: async () => [] }
    })
    vi.mocked(gateway.getCallMediaICEConfiguration).mockResolvedValue({ ice_servers: [], ice_transport_policy: 'all' })
    vi.mocked(gateway.exchangeCallMedia).mockResolvedValue('answer')
    vi.mocked(gateway.releaseCallMedia).mockResolvedValue(undefined)
  })
  afterEach(async () => {
    shutdownCallMedia()
    await settle()
    vi.useRealTimers()
    vi.unstubAllGlobals()
    vi.clearAllMocks()
  })

  for (const error of [
    new ApiError('gone', 404, 'call_not_found'),
    new ApiError('lease lost', 409, 'call_not_owned')
  ]) {
    it('ignores stale recovery rejection after a different call is connected: ' + error.code, async () => {
      syncCallMedia(session('first'))
      await settle()
      expect(callMediaState.status).toBe('active')
      const rejected = deferredAnswer()
      vi.mocked(gateway.exchangeCallMedia).mockReturnValueOnce(rejected.promise)
      FakePeer.peers.at(-1)!.change('failed')
      await settle()
      expect(callMediaState.status).toBe('recovering')
      expect(gateway.exchangeCallMedia).toHaveBeenCalledTimes(2)
      syncCallMedia(session('second'))
      await settle()
      expect(callMediaState.status).toBe('active')
      rejected.reject(error)
      await settle()
      expect(callMediaState.callID).toBe('second')
      expect(callMediaState.status).toBe('active')
      expect(callMediaState.recoveryPhase).toBe('idle')
      expect(callMediaState.error).toBe('')
    })
  }

  it('does not retry overlapping failed notifications or interpret media contention as lease loss', async () => {
    syncCallMedia(session('first'))
    await settle()
    const rejected = deferredAnswer()
    vi.mocked(gateway.exchangeCallMedia).mockReturnValueOnce(rejected.promise)
    FakePeer.peers.at(-1)!.change('failed')
    await settle()
    const rebuilding = FakePeer.peers.at(-1)!
    rebuilding.change('failed')
    await settle()
    expect(gateway.exchangeCallMedia).toHaveBeenCalledTimes(2)
    rejected.reject(new ApiError('media owner busy', 409, 'media_in_use'))
    await settle()
    expect(callMediaState.status).toBe('recovering')
    await vi.advanceTimersByTimeAsync(2000)
    expect(gateway.exchangeCallMedia).toHaveBeenCalledTimes(3)
    expect(callMediaState.status).toBe('active')
    expect(callMediaState.recoveryPhase).toBe('recovered')
  })

  it('clears the previous call recovery result when the next call connects', async () => {
    syncCallMedia(session('first'))
    await settle()
    FakePeer.peers.at(-1)!.change('failed')
    await settle()
    expect(callMediaState.recoveryPhase).toBe('recovered')
    expect(callMediaState.lastRecoveryDiagnostic?.outcome).toBe('recovered')
    syncCallMedia(session('second'))
    await settle()
    expect(callMediaState.status).toBe('active')
    expect(callMediaState.recoveryPhase).toBe('idle')
    expect(callMediaState.lastRecoveryDiagnostic).toBeNull()
  })
})
