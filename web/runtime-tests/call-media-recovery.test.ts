import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError, type CallSession } from '../src/api/types'
import { gateway, writeJSON } from '../src/api/client'
import { parseCallSession, createCallMediaICEPayload, createCallMediaPayload } from '../src/api/contract'
import {
  canRequestHandoff, cancelHandoff, createHandoff, handoff, receiveHandoff, reconcileHandoff
} from '../src/state/callHandoff'
import { callMediaState, shutdownCallMedia, syncCallMedia } from '../src/state/callMedia'
import { toggleCallMute } from '../src/state/callMedia'
import { audioState, setSelectedAudioInput } from '../src/state/audio'

vi.mock('../src/api/client', () => ({
  fixtureCallMediaPreview: false,
  writeJSON: vi.fn(),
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
    reconcileHandoff(null)
    shutdownCallMedia()
    await settle()
    vi.useRealTimers()
    vi.unstubAllGlobals()
    vi.clearAllMocks()
  })

  it('switches headset without opening a muted microphone and stops capture when permission is revoked', async () => {
    syncCallMedia(session('headset'))
    await settle()
    toggleCallMute()
    const switched=stream()
    const replaceTrack=vi.fn(async(track:MediaStreamTrack)=>{expect(track.enabled).toBe(false)})
    Object.assign(FakePeer.peers.at(-1)!,{getSenders:()=>[{track:{kind:'audio'},replaceTrack}]})
    Object.assign(navigator.mediaDevices,{getUserMedia:async()=>switched})
    try {
      setSelectedAudioInput('usb')
      await settle()
      expect(replaceTrack).toHaveBeenCalledOnce()
      expect(callMediaState.muted).toBe(true)
      expect(switched.getAudioTracks()[0]!.enabled).toBe(false)
      audioState.microphoneAccessStatus='denied'
      expect(switched.getAudioTracks()[0]!.stop).toHaveBeenCalledOnce()
      expect(callMediaState.inputRunning).toBe(false)
    } finally {
      shutdownCallMedia()
      setSelectedAudioInput('')
      audioState.microphoneAccessStatus='prompt'
    }
  })

  function deskCall(): CallSession {
    return parseCallSession({ ...session('desk/1'), control_state: 'occupied', handoff_available: true })
  }
  async function inviteDeskCall() {
    const call = deskCall()
    const refresh = vi.fn(async () => undefined)
    const expires_at = new Date(Date.now() + 20_000).toISOString()
    vi.mocked(writeJSON).mockResolvedValueOnce({ state: 'waiting', code: '123456', ticket: 'secret', expires_at })
      .mockResolvedValue({ state: 'invited', expires_at })
    await createHandoff(call, call.id, refresh)
    expect(writeJSON).toHaveBeenCalledWith('/api/v1/calls/desk%2F1/handoff', 'POST',
      { action: 'create' }, 200, undefined, 4000)
    expect(handoff.code).toBe('123456')
    receiveHandoff(call, call.id)
    expect(gateway.getCallMediaICEConfiguration).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(800)
    expect(handoff.stage).toBe('invited')
    expect(handoff.code).toBe('')
    expect(JSON.stringify(handoff)).not.toContain('secret')
    receiveHandoff(call, 'different-call')
    expect(gateway.getCallMediaICEConfiguration).not.toHaveBeenCalled()
    return { call, refresh }
  }

  it('requires an explicit server grant and binds both provisional requests to the ticket', async () => {
    expect(canRequestHandoff(session('owned'))).toBe(false)
    expect(canRequestHandoff({ ...deskCall(), handoff_available: false })).toBe(false)
    expect(canRequestHandoff({ ...deskCall(), phase: 'ringing' })).toBe(false)
    expect(createCallMediaICEPayload()).toEqual({})
    expect(createCallMediaICEPayload('secret')).toEqual({ handoff_ticket: 'secret' })
    expect(createCallMediaPayload('owner', 'offer', 'secret')).toEqual({
      owner_token: 'owner', offer_sdp: 'offer', handoff_ticket: 'secret'
    })
    const { call, refresh } = await inviteDeskCall()
    receiveHandoff(call, call.id)
    await settle()
    expect(reconcileHandoff(call)).toBe(true)
    expect(gateway.getCallMediaICEConfiguration).toHaveBeenCalledWith(call.id, expect.anything(), 'secret')
    expect(gateway.exchangeCallMedia).toHaveBeenCalledWith(call.id, expect.any(String), 'offer', expect.anything(), 'secret')
    expect(gateway.releaseCallMedia).not.toHaveBeenCalled()
    callMediaState.muted = true
    await vi.advanceTimersByTimeAsync(800)
    expect(vi.mocked(writeJSON).mock.calls.at(-1)?.[2]).toEqual({ action: 'status', ticket: 'secret' })
    callMediaState.muted = false
    vi.mocked(writeJSON).mockResolvedValueOnce({ state: 'accepted' })
    await vi.advanceTimersByTimeAsync(350)
    expect(vi.mocked(writeJSON).mock.calls.at(-1)?.[2]).toEqual({ action: 'status', ticket: 'secret', ready: true })
    expect(refresh).toHaveBeenCalledTimes(1)
    expect(reconcileHandoff({ ...call, control_state: 'owned' })).toBe(false)
    expect(handoff.stage).toBe('idle')
    syncCallMedia({ ...call, control_state: 'owned' })
    expect(gateway.exchangeCallMedia).toHaveBeenCalledTimes(1)
    shutdownCallMedia()
    await settle()
    expect(gateway.releaseCallMedia).toHaveBeenCalledTimes(1)
  })

  it('cancels pending transfer without releasing desk media, even after local ICE connected', async () => {
    const { call, refresh } = await inviteDeskCall()
    receiveHandoff(call, call.id)
    await settle()
    expect(callMediaState.status).toBe('active')
    cancelHandoff(call.id)
    await vi.advanceTimersByTimeAsync(1200)
    expect(handoff.stage).toBe('idle')
    expect(callMediaState.status).toBe('idle')
    expect(gateway.releaseCallMedia).not.toHaveBeenCalled()
    expect(vi.mocked(writeJSON).mock.calls.at(-1)?.[2]).toEqual({ action: 'cancel', ticket: 'secret' })
    expect(refresh).not.toHaveBeenCalled()
  })

  it('does not claim or release the phone on failed handoff negotiation', async () => {
    const { call } = await inviteDeskCall()
    vi.mocked(gateway.exchangeCallMedia).mockRejectedValueOnce(new Error('network'))
    receiveHandoff(call, call.id)
    await vi.advanceTimersByTimeAsync(800)
    expect(handoff.stage).toBe('failed')
    expect(gateway.releaseCallMedia).not.toHaveBeenCalled()
    expect(vi.mocked(writeJSON).mock.calls.at(-1)?.[2]).toEqual({ action: 'cancel', ticket: 'secret' })
  })

  it('ignores delayed invitation replies after line replacement and refuses expired tickets', async () => {
    const { call } = await inviteDeskCall()
    vi.setSystemTime(Date.now() + 21_000)
    receiveHandoff(call, call.id)
    expect(handoff.stage).toBe('expired')
    expect(gateway.exchangeCallMedia).not.toHaveBeenCalled()
    const expiry = new Date(Date.now() + 60_000).toISOString()
    vi.mocked(writeJSON).mockResolvedValueOnce({ state: 'waiting', code: '123456', ticket: 'late', expires_at: expiry })
    const creating = createHandoff(call, call.id, vi.fn())
    reconcileHandoff(session('another'))
    await creating
    expect(handoff.stage).toBe('idle')
    expect(vi.mocked(writeJSON).mock.calls.at(-1)?.[2]).toEqual({ action: 'cancel', ticket: 'late' })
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
