import { reactive, watch } from 'vue'
import { fixtureCallMediaPreview, gateway } from '../api/client'
import type { CallMediaICEConfiguration, CallSession } from '../api/types'
import { ApiError } from '../api/types'
import { resolvedLocale, translate } from '../i18n'
import { callRecoveryCopy, formatCallRecoveryFailure } from '../i18n/callRecoveryMessages'
import {
  applySelectedAudioOutput,
  audioState,
  cancelSelectedAudioOutputApplication,
  markAudioInputActive,
  markAudioInputError,
  markAudioInputInactive,
  markAudioInputSwitching,
  markAudioOutputInactive,
  refreshAudioDevices,
  selectedAudioInputConstraints
} from './audio'

export type CallMediaStatus =
  | 'idle'
  | 'unavailable'
  | 'requesting'
  | 'connecting'
  | 'recovering'
  | 'active'
  | 'error'

export type CallRecoveryPhase = 'idle' | 'recovering' | 'recovered' | 'ended' | 'failed'
export type CallRecoveryTrigger = '' | 'foreground' | 'webrtc' | 'pcm' | 'manual'

export interface CallRecoveryDiagnostic {
  trigger: CallRecoveryTrigger
  attempt: number
  outcome: 'recovered' | 'ended' | 'failed'
  stage: string
  durationMs: number
}

const ICE_GATHERING_TIMEOUT_MS = 5000
const MEDIA_RECOVERY_TIMEOUT_MS = 15_000
const MEDIA_RESTART_GRACE_MS = 2000
const MEDIA_RESTART_CONNECT_TIMEOUT_MS = 8000
const MEDIA_MAX_CONSECUTIVE_RESTARTS = 3
const MEDIA_MAX_TOTAL_RESTARTS = 12
const MEDIA_LOCK_PREFIX = 'modemdeck-call-media:'

export const callMediaState = reactive<{
  callID: string
  status: CallMediaStatus
  error: string
  muted: boolean
  playbackBlocked: boolean
  inputLevel: number
  inputDevice: string
  inputRunning: boolean
  testTonePlaying: boolean
  recoveryPhase: CallRecoveryPhase
  recoveryTrigger: CallRecoveryTrigger
  recoveryMessage: string
  recoveryAttempt: number
  recoveryDurationMs: number
  lastRecoveryDiagnostic: CallRecoveryDiagnostic | null
}>({
  callID: '',
  status: 'idle',
  error: '',
  muted: false,
  playbackBlocked: false,
  inputLevel: 0,
  inputDevice: '',
  inputRunning: false,
  testTonePlaying: false,
  recoveryPhase: 'idle',
  recoveryTrigger: '',
  recoveryMessage: '',
  recoveryAttempt: 0,
  recoveryDurationMs: 0,
  lastRecoveryDiagnostic: null
})

let generation = 0
let attemptedCallID = ''
let currentCallID = ''
let peer: RTCPeerConnection | undefined
let localStream: MediaStream | undefined
let remoteStream: MediaStream | undefined
let remoteAudio: HTMLAudioElement | undefined
let inputReplaceGeneration = 0
let queuedInputDeviceID: string | undefined
let inputSwitchPromise: Promise<void> | undefined
let recoveryTimeoutID: number | undefined
let mediaLockAbort: AbortController | undefined
let iceConfiguration: CallMediaICEConfiguration | undefined
let restartTimeoutID: number | undefined
let peerRecovering = false
let consecutiveRestarts = 0
let totalRestarts = 0
let recoveryStartedAt = 0
let recoveryAttemptSeq = 0
let restartInProgress = false
let endQuality: (()=>void)|undefined
let activeObservedAt: number | undefined

function recoveryCopy() { return callRecoveryCopy(resolvedLocale()) }

function resetRecoveryState(): void {
  recoveryStartedAt = 0
  recoveryAttemptSeq = 0
  callMediaState.recoveryPhase = 'idle'
  callMediaState.recoveryTrigger = ''
  callMediaState.recoveryMessage = ''
  callMediaState.recoveryAttempt = 0
  callMediaState.recoveryDurationMs = 0
  callMediaState.lastRecoveryDiagnostic = null
}

function recordRecoveryDiagnostic(
  trigger: CallRecoveryTrigger,
  outcome: CallRecoveryDiagnostic['outcome'],
  stage: string,
  attempt: number
): void {
  const durationMs = recoveryStartedAt > 0 ? Math.max(0, Date.now() - recoveryStartedAt) : 0
  callMediaState.recoveryDurationMs = durationMs
  callMediaState.lastRecoveryDiagnostic = { trigger, attempt, outcome, stage, durationMs }
}

export function markCallMediaEnded(): void {
  const attempt = recoveryAttemptSeq
  const trigger = callMediaState.recoveryTrigger
  stopResources()
  callMediaState.callID = ''
  callMediaState.status = 'idle'
  callMediaState.error = ''
  callMediaState.muted = false
  callMediaState.playbackBlocked = false
  callMediaState.recoveryPhase = 'ended'
  callMediaState.recoveryMessage = recoveryCopy().ended
  if (trigger) recordRecoveryDiagnostic(trigger, 'ended', 'call_state', attempt)
  recoveryStartedAt = 0
}

export function markCallMediaRecoveryFailed(
  reason: 'lease_lost' | 'sim_changed' | 'pcm_disconnected' | 'rebuild_failed',
  stage: string,
  trigger: CallRecoveryTrigger = callMediaState.recoveryTrigger || 'webrtc'
): void {
  const message = formatCallRecoveryFailure(reason, resolvedLocale())
  callMediaState.recoveryPhase = 'failed'
  callMediaState.recoveryTrigger = trigger
  callMediaState.recoveryMessage = message
  callMediaState.error = message
  recordRecoveryDiagnostic(trigger, 'failed', stage, recoveryAttemptSeq)
  recoveryStartedAt = 0
}

function beginCallMediaRecovery(trigger: CallRecoveryTrigger, newAttempt = true): number {
  if (newAttempt) recoveryAttemptSeq += 1
  if (recoveryStartedAt === 0) recoveryStartedAt = Date.now()
  callMediaState.recoveryPhase = 'recovering'
  callMediaState.recoveryTrigger = trigger
  callMediaState.recoveryAttempt = recoveryAttemptSeq
  callMediaState.recoveryMessage = recoveryCopy().recovering
  return recoveryAttemptSeq
}

type MediaOwnership = {
  ownerToken: string
  claimed: boolean
  handoffTicket?: string
  release: () => void
  cleanup: Promise<void>
}

let mediaOwnership: MediaOwnership | undefined

type MicrophonePipeline = {
  capture: MediaStream
  context: AudioContext
  source: MediaStreamAudioSourceNode
  gain: GainNode
  limiter: DynamicsCompressorNode
  destination: MediaStreamAudioDestinationNode
  track: MediaStreamTrack
  meter: AnalyserNode
  meterTimer: number
  cancelTone?: () => void
}

let microphonePipeline: MicrophonePipeline | undefined

function clearRecoveryWindow(): void {
  if (recoveryTimeoutID === undefined) return
  window.clearTimeout(recoveryTimeoutID)
  recoveryTimeoutID = undefined
}

function clearRestartWindow(): void {
  if (restartTimeoutID === undefined) return
  window.clearTimeout(restartTimeoutID)
  restartTimeoutID = undefined
}

function stopMicrophonePipeline(pipeline: MicrophonePipeline): void {
  pipeline.cancelTone?.()
  window.clearInterval(pipeline.meterTimer)
  pipeline.meter.disconnect()
  for (const track of pipeline.capture.getTracks()) track.stop()
  for (const track of pipeline.destination.stream.getTracks()) track.stop()
  pipeline.source.disconnect()
  pipeline.gain.disconnect()
  pipeline.limiter.disconnect()
  pipeline.destination.disconnect()
  void pipeline.context.close()
}

async function createMicrophonePipeline(
  capture: MediaStream
): Promise<MicrophonePipeline> {
  const context = new AudioContext()
  try {
    await context.resume()
    const source = context.createMediaStreamSource(capture)
    const gain = context.createGain()
    gain.gain.value = audioState.microphoneGain / 100

    const limiter = context.createDynamicsCompressor()
    limiter.threshold.value = -3
    limiter.knee.value = 0
    limiter.ratio.value = 20
    limiter.attack.value = 0.003
    limiter.release.value = 0.1

    const destination = context.createMediaStreamDestination()
    source.connect(gain).connect(limiter).connect(destination)
    const track = destination.stream.getAudioTracks()[0]
    if (!track) throw new Error(translate('runtime.microphoneTrackMissing'))

    // This measures the exact signal sent to WebRTC, never a separate test stream.
    const meter = context.createAnalyser()
    meter.fftSize = 1024
    limiter.connect(meter)
    const samples = new Float32Array(meter.fftSize)
    const input=capture.getAudioTracks()[0]
    input?.addEventListener?.('ended',()=>{
      if(microphonePipeline?.context!==context)return
      callMediaState.inputRunning=false
      markAudioInputError(translate('runtime.microphoneUnavailable'))
      void refreshAudioDevices()
    },{once:true})
    const meterTimer = window.setInterval(() => {
      if (microphonePipeline?.context !== context) return
      meter.getFloatTimeDomainData(samples)
      let peak = 0
      for (const sample of samples) peak = Math.max(peak, Math.abs(sample))
      callMediaState.inputLevel = callMediaState.muted ? 0 : Math.min(100, Math.round(peak * 100))
      callMediaState.inputRunning = context.state === 'running' && track.enabled &&
        !!input && input.readyState!=='ended' && !input.muted && input.enabled
      callMediaState.inputDevice = capture.getAudioTracks()[0]?.label || ''
    }, 100)
    return { capture, context, source, gain, limiter, destination, track, meter, meterTimer }
  } catch (error) {
    for (const track of capture.getTracks()) track.stop()
    void context.close()
    throw error
  }
}

function releasePeer(): void {
  const connection = peer
  if (!connection) return
  peer = undefined
  connection.onconnectionstatechange = null
  connection.ontrack = null
  connection.close()
}

function stopResources(): void {
  endQuality?.()
  endQuality=undefined
  generation += 1
  inputReplaceGeneration += 1
  queuedInputDeviceID = undefined
  currentCallID = ''
  clearRecoveryWindow()
  clearRestartWindow()
  peerRecovering = false
  restartInProgress = false
  iceConfiguration = undefined
  consecutiveRestarts = 0
  totalRestarts = 0
  mediaLockAbort?.abort()
  mediaLockAbort = undefined
  mediaOwnership?.release()

  releasePeer()
  if (microphonePipeline) {
    stopMicrophonePipeline(microphonePipeline)
    microphonePipeline = undefined
  } else {
    for (const track of localStream?.getTracks() || []) track.stop()
  }
  for (const track of remoteStream?.getTracks() || []) track.stop()
  localStream = undefined
  remoteStream = undefined

  if (remoteAudio) {
    cancelSelectedAudioOutputApplication(remoteAudio)
    remoteAudio.pause()
    remoteAudio.srcObject = null
    remoteAudio.remove()
    remoteAudio = undefined
  }
  callMediaState.inputLevel = 0
  callMediaState.inputRunning = false
  callMediaState.inputDevice = ''
  callMediaState.testTonePlaying = false
  markAudioInputInactive()
  markAudioOutputInactive()
}

function setIdle(status: 'idle' | 'unavailable', callID = ''): void {
  stopResources()
  resetRecoveryState()
  callMediaState.callID = callID
  callMediaState.status = status
  callMediaState.error = ''
  callMediaState.muted = false
  callMediaState.playbackBlocked = false
}

function mediaError(error: unknown): string {
  if (error instanceof ApiError && error.code === 'turn_unavailable') {
    return translate('runtime.externalCallTURNUnavailable')
  }
  if (error instanceof DOMException) {
    if (error.name === 'NotAllowedError') return translate('runtime.microphoneUnauthorized')
    if (error.name === 'NotFoundError' || error.name === 'OverconstrainedError') {
      return audioState.selectedInputID
        ? translate('runtime.microphoneUnavailable')
        : translate('runtime.noMicrophone')
    }
    if (error.name === 'NotReadableError') return translate('runtime.microphoneBusy')
  }
  return error instanceof Error ? error.message : translate('runtime.callAudioFailed')
}

function waitForICEGathering(connection: RTCPeerConnection): Promise<void> {
  if (connection.iceGatheringState === 'complete') return Promise.resolve()

  return new Promise((resolve, reject) => {
    const timeout = window.setTimeout(() => {
      connection.removeEventListener('icegatheringstatechange', onStateChange)
      reject(new Error(translate('runtime.audioNegotiationTimeout')))
    }, ICE_GATHERING_TIMEOUT_MS)
    const onStateChange = () => {
      if (connection.iceGatheringState !== 'complete') return
      window.clearTimeout(timeout)
      connection.removeEventListener('icegatheringstatechange', onStateChange)
      resolve()
    }
    connection.addEventListener('icegatheringstatechange', onStateChange)
  })
}

let playRevision=0
async function playRemoteAudio(): Promise<void> {
  const element = remoteAudio
  if (!element) return
  element.volume = audioState.callVolume / 100
  const revision=++playRevision
  const applied=await applySelectedAudioOutput(element)
  if(revision!==playRevision || remoteAudio!==element)return
  if (!applied) {
    element.pause()
    callMediaState.playbackBlocked = true
    return
  }
  await element.play().then(
    () => {
      if(revision===playRevision&&remoteAudio===element)callMediaState.playbackBlocked = false
    },
    () => {
      if(revision===playRevision&&remoteAudio===element)callMediaState.playbackBlocked = true
    }
  )
}

function attachRemoteAudio(stream: MediaStream): void {
  if (!remoteAudio) {
    remoteAudio = document.createElement('audio')
    remoteAudio.autoplay = false
    remoteAudio.setAttribute('playsinline', '')
    remoteAudio.hidden = true
    document.body.append(remoteAudio)
  }
  remoteAudio.srcObject = stream
  void playRemoteAudio()
}

function failConnection(callID: string, token: number, error: unknown): void {
  if (generation !== token || currentCallID !== callID) return
  if (callMediaState.recoveryPhase === 'recovering') {
    markCallMediaRecoveryFailed('rebuild_failed', 'connection_failed')
  }
  stopResources()
  callMediaState.callID = callID
  callMediaState.status = 'error'
  callMediaState.error = mediaError(error)
  callMediaState.muted = false
  markAudioInputError(callMediaState.error)
}

function beginRecoveryWindow(callID: string, token: number): void {
  if (recoveryTimeoutID !== undefined) return
  recoveryTimeoutID = window.setTimeout(() => {
    recoveryTimeoutID = undefined
    failConnection(
      callID,
      token,
      new Error(translate('runtime.callAudioConnectionFailed'))
    )
  }, MEDIA_RECOVERY_TIMEOUT_MS)
}

function iceServerList(configuration: CallMediaICEConfiguration) {
  return configuration.ice_servers.map(server => ({
    urls: server.urls,
    ...(server.username ? { username: server.username } : {}),
    ...(server.credential ? { credential: server.credential } : {})
  }))
}

// establishPeer builds a peer for the call and completes one offer/answer
// exchange with the server. It is shared by the first connection and by every
// renegotiation: when ICE breaks, the only reliable recovery is a new transport
// with fresh candidates, because waiting on a dead candidate pair never
// recovers. The server tolerates the repeat exchange as long as the browser
// presents the owner token it already holds.
async function establishPeer(
  callID: string,
  token: number,
  ownership: MediaOwnership,
  configuration: CallMediaICEConfiguration,
  pipeline: MicrophonePipeline,
  signal: AbortSignal
): Promise<RTCPeerConnection> {
  const connection = new RTCPeerConnection({
    iceServers: iceServerList(configuration),
    iceTransportPolicy: configuration.ice_transport_policy
  })
  peer = connection

  connection.ontrack = event => {
    if (generation !== token || currentCallID !== callID || peer !== connection) return
    const stream = event.streams[0] ?? new MediaStream([event.track])
    remoteStream = stream
    attachRemoteAudio(stream)
  }
  connection.onconnectionstatechange = () => {
    if (generation !== token || currentCallID !== callID || peer !== connection) return
    handleConnectionState(callID, token, ownership, signal, connection)
  }

  for (const track of pipeline.destination.stream.getAudioTracks()) {
    connection.addTrack(track, pipeline.destination.stream)
  }
  const offer = await connection.createOffer()
  await connection.setLocalDescription(offer)
  await waitForICEGathering(connection)
  if (generation !== token || currentCallID !== callID || peer !== connection) {
    return connection
  }

  const offerSDP = connection.localDescription?.sdp
  if (!offerSDP) throw new Error(translate('runtime.audioOfferMissing'))
  ownership.claimed = !ownership.handoffTicket
  const answerSDP = await gateway.exchangeCallMedia(
    callID,
    ownership.ownerToken,
    offerSDP,
    signal,
    ownership.handoffTicket
  )
  if (generation !== token || currentCallID !== callID || peer !== connection) {
    return connection
  }
  await connection.setRemoteDescription({ type: 'answer', sdp: answerSDP })
  return connection
}

function handleConnectionState(
  callID: string,
  token: number,
  ownership: MediaOwnership,
  signal: AbortSignal,
  connection: RTCPeerConnection
): void {
  const state = connection.connectionState
  if (state === 'connected') {
    const wasRecovering = peerRecovering || callMediaState.recoveryPhase === 'recovering'
    peerRecovering = false
    consecutiveRestarts = 0
    clearRestartWindow()
    clearRecoveryWindow()
    callMediaState.status = 'active'
    if (wasRecovering) {
      callMediaState.recoveryPhase = 'recovered'
      callMediaState.recoveryMessage = recoveryCopy().recovered
      recordRecoveryDiagnostic(
        callMediaState.recoveryTrigger || 'webrtc',
        'recovered',
        'webrtc_connected',
        recoveryAttemptSeq
      )
      recoveryStartedAt = 0
    }
    if(!endQuality)void import('./quality').then(({observeQuality})=>{
      if(token===generation&&peer===connection&&!endQuality) {
        endQuality=observeQuality(()=>peer, callMediaState,
          ()=>[microphonePipeline?.context, remoteStream, remoteAudio,microphonePipeline?.meter], activeObservedAt)
      }
    }).catch(()=>{ /* An unavailable diagnostic chunk must never interrupt audio. */ })
    callMediaState.error = ''
    return
  }
  if (state === 'connecting') {
    callMediaState.status = peerRecovering ? 'recovering' : 'connecting'
    return
  }
  if (state === 'disconnected' || state === 'failed') {
    if (ownership.handoffTicket) {
      failConnection(callID, token, new Error(translate('runtime.callAudioConnectionFailed')))
      return
    }
    peerRecovering = true
    clearRecoveryWindow()
    callMediaState.status = 'recovering'
    callMediaState.error = ''
    if (callMediaState.recoveryPhase !== 'recovering') beginCallMediaRecovery('webrtc', false)
    if (iceConfiguration && microphonePipeline) {
      scheduleRestart(
        callID,
        token,
        ownership,
        signal,
        state === 'failed' ? 0 : MEDIA_RESTART_GRACE_MS
      )
    } else {
      beginRecoveryWindow(callID, token)
    }
    return
  }
  if (state === 'closed') {
    failConnection(
      callID,
      token,
      new Error(translate('runtime.callAudioConnectionFailed'))
    )
  }
}

function scheduleRestart(
  callID: string,
  token: number,
  ownership: MediaOwnership,
  signal: AbortSignal,
  delayMS: number
): void {
  if (restartTimeoutID !== undefined || restartInProgress) return
  restartTimeoutID = window.setTimeout(() => {
    restartTimeoutID = undefined
    void attemptRestart(callID, token, ownership, signal)
  }, delayMS)
}

function waitForConnection(
  connection: RTCPeerConnection,
  timeoutMS: number
): Promise<boolean> {
  const state = connection.connectionState
  if (state === 'connected') return Promise.resolve(true)
  if (state === 'failed' || state === 'closed') return Promise.resolve(false)

  return new Promise(resolve => {
    const finish = (): void => {
      window.clearTimeout(timeoutID)
      connection.removeEventListener('connectionstatechange', onStateChange)
      resolve(connection.connectionState === 'connected')
    }
    const onStateChange = (): void => {
      const next = connection.connectionState
      if (next === 'connected' || next === 'failed' || next === 'closed') finish()
    }
    const timeoutID = window.setTimeout(finish, timeoutMS)
    connection.addEventListener('connectionstatechange', onStateChange)
  })
}

async function attemptRestart(
  callID: string,
  token: number,
  ownership: MediaOwnership,
  signal: AbortSignal
): Promise<void> {
  if (generation !== token || currentCallID !== callID) return
  const configuration = iceConfiguration
  const pipeline = microphonePipeline
  if (
    !configuration ||
    !pipeline ||
    signal.aborted ||
    consecutiveRestarts >= MEDIA_MAX_CONSECUTIVE_RESTARTS ||
    totalRestarts >= MEDIA_MAX_TOTAL_RESTARTS
  ) {
    markCallMediaRecoveryFailed('rebuild_failed', 'restart_exhausted', callMediaState.recoveryTrigger || 'webrtc')
    failConnection(
      callID,
      token,
      new Error(recoveryCopy().rebuildFailed)
    )
    return
  }
  if (restartInProgress) return
  restartInProgress = true
  const attempt = beginCallMediaRecovery(callMediaState.recoveryTrigger || 'webrtc')
  consecutiveRestarts += 1
  totalRestarts += 1
  callMediaState.status = 'recovering'
  releasePeer()

  // Assigned on every path that reaches the read below: the early return
  // inside the try leaves the function before `connected` is used.
  let connected: boolean
  try {
    const connection = await establishPeer(
      callID,
      token,
      ownership,
      configuration,
      pipeline,
      signal
    )
    if (generation !== token || currentCallID !== callID || peer !== connection || attempt !== recoveryAttemptSeq) return
    connected = await waitForConnection(connection, MEDIA_RESTART_CONNECT_TIMEOUT_MS)
  } catch (error) {
    // An offer can fail after its peer was retired when the user switched calls.
    if (generation !== token || currentCallID !== callID || attempt !== recoveryAttemptSeq) return
    if (error instanceof ApiError) {
      if (error.code === 'call_not_found' || error.code === 'call_not_active') {
        markCallMediaEnded()
        return
      }
      if (error.code === 'call_not_owned' || error.code === 'line_in_use') {
        markCallMediaRecoveryFailed('lease_lost', 'lease_rejected')
        failConnection(callID, token, new Error(recoveryCopy().leaseLost))
        return
      }
      if (error.status === 401 || error.status === 403) {
        failConnection(callID, token, error)
        return
      }
    }
    connected = false
  } finally {
    if (generation === token && currentCallID === callID) restartInProgress = false
  }
  if (generation !== token || currentCallID !== callID || attempt !== recoveryAttemptSeq) return
  if (connected) {
    consecutiveRestarts = 0
    clearRecoveryWindow()
    callMediaState.status = 'active'
    callMediaState.error = ''
    if (callMediaState.recoveryPhase === 'recovering') {
      callMediaState.recoveryPhase = 'recovered'
      callMediaState.recoveryMessage = recoveryCopy().recovered
      recordRecoveryDiagnostic(callMediaState.recoveryTrigger || 'webrtc', 'recovered', 'webrtc_reconnected', attempt)
      recoveryStartedAt = 0
    }
    return
  }
  scheduleRestart(
    callID,
    token,
    ownership,
    signal,
    MEDIA_RESTART_GRACE_MS * consecutiveRestarts
  )
}

async function connect(
  callID: string,
  token: number,
  ownership: MediaOwnership,
  signal: AbortSignal
): Promise<void> {
  let pendingMicrophone: MediaStream | undefined
  let pendingPipeline: MicrophonePipeline | undefined
  try {
    callMediaState.status = 'requesting'
    if (!navigator.mediaDevices?.getUserMedia) {
      throw new Error(translate('runtime.microphoneHTTPSRequired'))
    }
    const configuration = await gateway.getCallMediaICEConfiguration(
      callID,
      signal,
      ownership.handoffTicket
    )
    if (generation !== token || currentCallID !== callID) return
    iceConfiguration = configuration
    pendingMicrophone = await navigator.mediaDevices.getUserMedia({
      audio: selectedAudioInputConstraints(),
      video: false
    })
    pendingPipeline = await createMicrophonePipeline(pendingMicrophone)
    if (generation !== token || currentCallID !== callID) {
      stopMicrophonePipeline(pendingPipeline)
      return
    }
    const microphone = pendingMicrophone
    const pipeline = pendingPipeline
    localStream = microphone
    microphonePipeline = pipeline
    pendingMicrophone = undefined
    pendingPipeline = undefined
    markAudioInputActive()

    callMediaState.status = 'connecting'
    await establishPeer(callID, token, ownership, configuration, pipeline, signal)
  } catch (error) {
    if (pendingPipeline) stopMicrophonePipeline(pendingPipeline)
    else for (const track of pendingMicrophone?.getTracks() || []) track.stop()
    failConnection(callID, token, error)
  }
}

async function ownAndConnect(
  callID: string,
  token: number,
  controller: AbortController,
  handoffTicket?: string
): Promise<void> {
  try {
    if (!navigator.locks?.request) {
      throw new Error(translate('runtime.callAudioFailed'))
    }
    await navigator.locks.request(
      `${MEDIA_LOCK_PREFIX}${callID}`,
      { mode: 'exclusive', signal: controller.signal },
      async lock => {
        if (!lock || generation !== token || currentCallID !== callID) return

        let releaseLock: () => void = () => undefined
        const released = new Promise<void>(resolve => {
          releaseLock = resolve
        })
        let completeCleanup: () => void = () => undefined
        const cleanup = new Promise<void>(resolve => {
          completeCleanup = resolve
        })
        const ownership: MediaOwnership = {
          ownerToken: globalThis.crypto.randomUUID(),
          claimed: false,
          handoffTicket,
          release: releaseLock,
          cleanup
        }
        mediaOwnership = ownership
        try {
          await connect(callID, token, ownership, controller.signal)
          await released
        } finally {
          try {
            if (ownership.claimed) {
              await gateway
                .releaseCallMedia(callID, ownership.ownerToken)
                .catch(() => undefined)
            }
          } finally {
            if (mediaOwnership === ownership) mediaOwnership = undefined
            completeCleanup()
          }
        }
      }
    )
  } catch (error) {
    if (controller.signal.aborted || generation !== token || currentCallID !== callID) {
      return
    }
    failConnection(callID, token, error)
  } finally {
    if (mediaLockAbort === controller) mediaLockAbort = undefined
  }
}

// The peer may connect while the desk phone still owns the call. Only
// promote this specific pending peer after the server confirms the switch.
export function acceptHandoffMedia(callID: string, ticket: string): void {
  if (currentCallID === callID && mediaOwnership?.handoffTicket === ticket) {
    mediaOwnership.handoffTicket = undefined
    mediaOwnership.claimed = true
  }
}

export function syncCallMedia(session: CallSession | null, handoffTicket?: string): void {
  if (fixtureCallMediaPreview) {
    if (!session || session.phase !== 'active') {
      attemptedCallID = ''
      setIdle('idle')
      return
    }
    if (callMediaState.callID === session.id && callMediaState.status === 'active') return
    setIdle('idle')
    callMediaState.callID = session.id
    callMediaState.status = 'active'
    return
  }
  if (!session || session.phase !== 'active') {
    attemptedCallID = ''
    setIdle('idle')
    return
  }
  if (!session.media_available && !handoffTicket) {
    attemptedCallID = ''
    setIdle('unavailable', session.id)
    return
  }
  if (currentCallID === session.id || attemptedCallID === session.id) return

  stopResources()
  if (callMediaState.callID !== session.id || callMediaState.recoveryPhase !== 'recovering') resetRecoveryState()
  attemptedCallID = session.id
  // A manual retry is not a new answer. Start before media negotiation.
  activeObservedAt = callMediaState.callID === session.id ? undefined : performance.now()
  currentCallID = session.id
  callMediaState.callID = session.id
  callMediaState.status = 'requesting'
  callMediaState.error = ''
  callMediaState.muted = false
  callMediaState.playbackBlocked = false
  const token = generation
  const controller = new AbortController()
  mediaLockAbort = controller
  void ownAndConnect(session.id, token, controller, handoffTicket)
}

export function canRecoverCallMedia(callID: string): boolean {
  return (
    Boolean(callID) &&
    callMediaState.callID === callID &&
    callMediaState.status === 'error'
  )
}

export function retryCallMedia(session: CallSession | null, trigger: CallRecoveryTrigger = 'manual'): void {
  if (!session || session.phase !== 'active' || !session.media_available || currentCallID === session.id) return
  if (callMediaState.callID === session.id) beginCallMediaRecovery(trigger)
  attemptedCallID = ''
  syncCallMedia(session)
}

export function toggleCallMute(): void {
  if (fixtureCallMediaPreview) {
    if (callMediaState.status === 'active') {
      callMediaState.muted = !callMediaState.muted
    }
    return
  }
  if (!localStream) return
  const muted = !callMediaState.muted
  for (const track of localStream.getAudioTracks()) track.enabled = !muted
  for (const track of microphonePipeline?.destination.stream.getAudioTracks() || []) {
    track.enabled = !muted
  }
  callMediaState.muted = muted
}

export function resumeCallAudio(): void {
  if (!remoteAudio) return
  void playRemoteAudio()
}

async function replaceCallInput(deviceID: string): Promise<void> {
  if (!peer || !localStream || !microphonePipeline || !currentCallID) return
  const connection = peer
  const stream = localStream
  const pipeline = microphonePipeline
  const callID = currentCallID
  const token = ++inputReplaceGeneration
  let replacement: MediaStream | undefined
  let replacementPipeline: MicrophonePipeline | undefined

  markAudioInputSwitching()
  try {
    replacement = await navigator.mediaDevices.getUserMedia({
      audio: selectedAudioInputConstraints(deviceID),
      video: false
    })
    replacementPipeline = await createMicrophonePipeline(replacement)
    if (
      token !== inputReplaceGeneration ||
      connection !== peer ||
      stream !== localStream ||
      callID !== currentCallID
    ) {
      stopMicrophonePipeline(replacementPipeline)
      return
    }

    const newTrack = replacementPipeline.track
    const sender = connection
      .getSenders()
      .find(candidate => candidate.track?.kind === 'audio')
    if (!newTrack || !sender) throw new Error(translate('runtime.microphoneTrackMissing'))

    // Switching an unplugged headset must never unmute a private call.
    for(const track of replacement.getAudioTracks())track.enabled=!callMediaState.muted
    newTrack.enabled=!callMediaState.muted
    await sender.replaceTrack(newTrack)
    if (
      token !== inputReplaceGeneration ||
      connection !== peer ||
      stream !== localStream ||
      callID !== currentCallID
    ) {
      stopMicrophonePipeline(replacementPipeline)
      return
    }

    localStream = replacement
    microphonePipeline = replacementPipeline
    replacement = undefined
    replacementPipeline = undefined
    stopMicrophonePipeline(pipeline)
    for(const track of localStream.getAudioTracks())track.enabled=!callMediaState.muted
    newTrack.enabled=!callMediaState.muted
    markAudioInputActive()
    void refreshAudioDevices()
  } catch (error) {
    if (replacementPipeline) stopMicrophonePipeline(replacementPipeline)
    else for (const track of replacement?.getTracks() || []) track.stop()
    if (token !== inputReplaceGeneration || callID !== currentCallID) return
    markAudioInputError(mediaError(error))
  }
}

export function reconnectCallInput() {
  if(peer && localStream && currentCallID) queueCallInputReplacement(audioState.selectedInputID)
}

function queueCallInputReplacement(deviceID: string): void {
  queuedInputDeviceID = deviceID
  if (inputSwitchPromise) return

  inputSwitchPromise = (async () => {
    while (queuedInputDeviceID !== undefined) {
      const nextDeviceID = queuedInputDeviceID
      queuedInputDeviceID = undefined
      await replaceCallInput(nextDeviceID)
    }
  })().finally(() => {
    inputSwitchPromise = undefined
  })
}

export function shutdownCallMedia(): void {
  attemptedCallID = ''
  setIdle('idle')
}

export async function releaseCallMediaForSessionEnd(): Promise<void> {
  const ownership = mediaOwnership
  shutdownCallMedia()
  if (ownership?.claimed) await ownership.cleanup
}

watch(
  () => audioState.microphoneAccessStatus,
  (state,previous)=>{
    if(!localStream||!currentCallID)return
    if(state==='denied'||(state==='prompt'&&previous==='granted')) {
      inputReplaceGeneration++
      queuedInputDeviceID=undefined
      for(const track of localStream.getAudioTracks())track.stop()
      callMediaState.inputRunning=false
      markAudioInputError(translate('runtime.microphoneUnauthorized'))
    }
  }, {flush:'sync'}
)

watch(
  () => [audioState.selectedOutputID, audioState.devicesRevision] as const,
  () => {
    if (remoteAudio) void playRemoteAudio()
  }
)

watch(
  () => audioState.callVolume,
  volume => {
    if (remoteAudio) remoteAudio.volume = volume / 100
  }
)

watch(
  () => audioState.microphoneGain,
  gain => {
    const pipeline = microphonePipeline
    if (!pipeline) return
    pipeline.gain.gain.setTargetAtTime(
      gain / 100,
      pipeline.context.currentTime,
      0.015
    )
  }
)

watch(
  () => audioState.selectedInputID,
  deviceID => {
    if (peer && localStream && currentCallID) queueCallInputReplacement(deviceID)
  }
)

// An explicit, bounded diagnostic signal goes only to the remote call. It is
// never connected to the local speakers and does not change microphone gain.
export async function sendCallTestTone(): Promise<void> {
  const pipeline = microphonePipeline
  if (!pipeline || callMediaState.status !== 'active' || callMediaState.muted || callMediaState.testTonePlaying) return
  callMediaState.testTonePlaying = true
  try {
    await pipeline.context.resume()
    if (microphonePipeline !== pipeline) return
    const { createRemoteTestTone } = await import('./callTone')
    if (microphonePipeline !== pipeline) return
    const tone = createRemoteTestTone(pipeline.context, pipeline.destination)
    pipeline.cancelTone = tone.cancel
    await tone.done
    pipeline.cancelTone = undefined
  } catch (error) {
    if (microphonePipeline === pipeline) callMediaState.error = mediaError(error)
  } finally {
    if (microphonePipeline === pipeline) callMediaState.testTonePlaying = false
  }
}
