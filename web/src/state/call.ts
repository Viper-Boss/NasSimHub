import { handoff, handoffRuntime } from './handoffState'
import { allowAlert } from './hubLayout'
import { reactive } from 'vue'
import { redialGeneration, redialNumbers, rememberDialedNumber, resetRedial } from './redial'
import type { Router } from 'vue-router'
import { gateway } from '../api/client'
import type {
  ActiveCallSnapshot,
  CallAction,
  CallSession,
  OutgoingCallReservation,
  ResourceStatus
} from '../api/types'
import { ApiError } from '../api/types'
import { translate } from '../i18n'
import { showBrowserNotification } from './browserNotifications'
import { clearEndedAndroidCalls } from './androidCompanion'
import { syncCallSounds } from './browserSounds'
import {
  capabilityReason,
  contactForNumber,
  displayPhoneNumber,
  lineForKey,
  lineLabel
} from './workspace'
import { closeDialer, showCallSurface } from './ui'
import {
  canRecoverCallMedia,
  markCallMediaEnded,
  retryCallMedia,
  shutdownCallMedia,
  syncCallMedia
} from './callMedia'
import { preferredCallRecording, syncCallRecording } from './recording'

const TERMINAL_PHASES = new Set<CallSession['phase']>(['ended', 'failed'])
const LEASED_PHASES = new Set<CallSession['phase']>([
  'dialing',
  'ringing',
  'connecting',
  'active'
])
const CALL_LEASE_HEARTBEAT_MS = 5_000
const NOTIFIED_CALL_HISTORY_LIMIT = 256

type PendingCallAction = '' | 'dial' | CallAction | 'dtmf'

let runtimeStarted = false
let activeCallRefreshRequested = false
let activeCallRefreshLoop: Promise<void> | undefined
let mutationEpoch = 0
let runtimeGeneration = 0
let deferredRuntimeCallRefresh = false
let activeRouter: Router | undefined
let callLeaseRenewal: Promise<void> | undefined
let callLeaseRenewalCallID = ''
let callLeaseRenewalGeneration = 0
let callLeaseHeartbeatTimer: number | undefined
const notifiedIncomingCallIDs = new Set<string>()

export const callState = reactive<{
  sessions: CallSession[]
  reservations: OutgoingCallReservation[]
  selectedCallID: string
  session: CallSession | null
  owned: boolean
  dtmfDigits: string
  busy: boolean
  pendingAction: PendingCallAction
  pendingDial: { lineID: string; number: string } | null
  error: string
  errorStatus: number
  fraudGuard: boolean
  syncStatus: ResourceStatus
  syncError: string
}>({
  sessions: [],
  reservations: [],
  selectedCallID: '',
  session: null,
  owned: false,
  dtmfDigits: '',
  busy: false,
  pendingAction: '',
  pendingDial: null,
  error: '',
  errorStatus: 0,
  fraudGuard: false,
  syncStatus: 'idle',
  syncError: ''
})

export function isLiveCallSession(session: CallSession): boolean {
  return !TERMINAL_PHASES.has(session.phase)
}

function foregroundPriority(session: CallSession): number {
  if (session.control_state === 'owned') return 0
  if (session.id === handoff.id && ['connecting','accepted'].includes(handoff.stage)) return 0.5
  if (
    session.control_state === 'available' &&
    session.direction === 'incoming' &&
    session.phase === 'ringing'
  ) {
    return 1
  }
  // After transferring the foreground call away, keep our parked SIM reachable.
  if (session.held_by_me && session.phase === 'active') return 1.5
  if (session.control_state === 'occupied') return 2
  return 3
}

export function selectForegroundSession(
  sessions: CallSession[],
  selectedCallID = ''
): CallSession | null {
  const liveSessions = sessions.filter(isLiveCallSession)
  if (liveSessions.length === 0) return null

  const priority = Math.min(...liveSessions.map(foregroundPriority))
  const selected = liveSessions.find(session => session.id === selectedCallID)
  if (selected && foregroundPriority(selected) === priority) return selected
  return liveSessions.find(session => foregroundPriority(session) === priority) || null
}

export function occupiedLineIDs(
  sessions: readonly CallSession[] = callState.sessions,
  reservations: readonly OutgoingCallReservation[] = callState.reservations
): Set<string> {
  const result = new Set<string>()
  for (const session of sessions) {
    const lineID = session.line_id.trim()
    if (isLiveCallSession(session) && lineID) result.add(lineID)
  }
  for (const reservation of reservations) {
    const lineID = reservation.line_id.trim()
    if (lineID) result.add(lineID)
  }
  return result
}

export function lineHasActiveCall(
  lineID: string,
  sessions: readonly CallSession[] = callState.sessions
): boolean {
  const normalizedLineID = lineID.trim()
  return Boolean(
    normalizedLineID &&
      sessions.some(
        session =>
          isLiveCallSession(session) && session.line_id.trim() === normalizedLineID
      )
  )
}

export function lineIsOccupied(
  lineID: string,
  sessions: readonly CallSession[] = callState.sessions,
  reservations: readonly OutgoingCallReservation[] = callState.reservations
): boolean {
  const normalizedLineID = lineID.trim()
  return Boolean(
    normalizedLineID &&
      (lineHasActiveCall(normalizedLineID, sessions) ||
        reservations.some(
          reservation => reservation.line_id.trim() === normalizedLineID
        ))
  )
}

// A queued caller can hang up and another caller can reuse that line before
// a pointer click or browser notification is delivered. Never retarget it.
export function showActiveCallForLine(lineID: string, expectedID?: string): boolean {
  if (callState.busy || !lineID.trim()) return false
  const normalizedLineID = lineID.trim()
  const selected = callState.sessions.find(
    session =>
      isLiveCallSession(session) &&
      session.line_id.trim() === normalizedLineID &&
      (expectedID === undefined || session.id === expectedID)
  )
  if (!selected) return false

  const foreground = selectForegroundSession(callState.sessions, selected.id)
  if (!foreground || foreground.id !== selected.id) return false
  applyForegroundSession(foreground)
  showCallSurface()
  return foreground.id === selected.id
}

function requestError(error: unknown, fallback: string): { message: string; status: number } {
  return {
    message: error instanceof Error ? error.message : fallback,
    status: error instanceof ApiError ? error.status : 0
  }
}

function ownedSession(): CallSession | null {
  if (
    callState.session &&
    isLiveCallSession(callState.session) &&
    callState.session.control_state === 'owned'
  ) {
    return callState.session
  }
  return (
    callState.sessions.find(
      session => isLiveCallSession(session) && session.control_state === 'owned'
    ) || null
  )
}

function clearForegroundSession(ended = false): void {
  handoffRuntime.reconcile?.(null)
  const hadLive = callState.session !== null
  callState.selectedCallID = ''
  callState.session = null
  callState.owned = false
  callState.dtmfDigits = ''
  syncCallSounds(null)
  if (ended && hadLive) markCallMediaEnded()
  else syncCallMedia(null)
  syncCallRecording(null)
}

function applyForegroundSession(session: CallSession): void {
  const newCall = callState.session?.id !== session.id
  const owned = session.control_state === 'owned'
  const incomingAvailable =
    session.direction === 'incoming' &&
    session.phase === 'ringing' &&
    session.control_state === 'available'
  const claimedIncomingRinging =
    owned &&
    session.direction === 'incoming' &&
    session.phase === 'ringing'
  if (newCall) {
    callState.dtmfDigits = ''
    callState.error = ''
    callState.errorStatus = 0
  }
  callState.selectedCallID = session.id
  callState.session = session
  callState.owned = owned
  if (newCall && (owned || incomingAvailable)) showCallSurface()
  // A quiet foreground line must not silence an allowed parallel call.
  // Keep the selected controls on the same session, independent of sound.
  const audible = incomingAvailable && !allowAlert(session.remote_number)
    ? callState.sessions.find(other =>
        other.id !== session.id && other.control_state === 'available' &&
        other.direction === 'incoming' && other.phase === 'ringing' &&
        allowAlert(other.remote_number)
      ) ?? null
    : session
  syncCallSounds(
    owned && !claimedIncomingRinging ? session : incomingAvailable ? audible : null
  )
  if (!handoffRuntime.reconcile?.(session)) syncCallMedia(owned ? session : null)
  syncCallRecording(owned || incomingAvailable ? session : null)
  if (owned) void renewActiveCallLease()
}

let pendingActionObservation: { id: string; action: CallAction; message: string } | null = null

function reconcileActiveSnapshot(
  snapshot: ActiveCallSnapshot,
  preferredCallID = callState.selectedCallID
): void {
  const liveSessions = snapshot.calls.filter(isLiveCallSession)
  const pending = pendingActionObservation
  if (pending) {
    const target = liveSessions.find(session => session.id === pending.id)
    const observed = pending.action === 'answer'
      ? target?.phase === 'active' && target.control_state === 'owned'
      : !target
    if (observed) {
      pendingActionObservation = null
      if (callState.error === pending.message) {
        callState.error = ''
        callState.errorStatus = 0
      }
    }
  }
  callState.sessions = liveSessions
  callState.reservations = snapshot.reservations.slice()
  clearEndedAndroidCalls(liveSessions.filter(call => call.direction === 'incoming' &&
    call.phase === 'ringing' && call.control_state === 'available').map(call => call.id))
  for (const session of liveSessions) showIncomingCallNotification(session)

  const foreground = selectForegroundSession(liveSessions, preferredCallID)
  if (foreground) {
    applyForegroundSession(foreground)
  } else {
    clearForegroundSession(true)
  }
}

export function acceptRuntimeActiveCalls(snapshot: ActiveCallSnapshot): void {
  if (!runtimeStarted) return
  if (callState.busy) {
    // Runtime events are deduplicated upstream. Dropping this event would
    // permanently lose a remote hangup arriving before a command receipt.
    // Re-read authority after the mutation; never replay an older receipt.
    deferredRuntimeCallRefresh = true
    return
  }
  mutationEpoch += 1
  reconcileActiveSnapshot(snapshot)
  callState.syncStatus = 'ready'
  callState.syncError = ''
}

function acceptSession(session: CallSession): void {
  const sessions = callState.sessions.slice()
  const index = sessions.findIndex(candidate => candidate.id === session.id)
  if (index >= 0) sessions[index] = session
  else sessions.push(session)
  reconcileActiveSnapshot(
    {
      calls: sessions,
      reservations: callState.reservations
    },
    session.id
  )
}

function sessionCanRenewBrowserLease(session: CallSession): boolean {
  return LEASED_PHASES.has(session.phase)
}

function handleCallLeaseRenewalFailure(callID: string, error: unknown): void {
  if (
    ownedSession()?.id === callID &&
    error instanceof ApiError &&
    (error.status === 404 || error.status === 409)
  ) {
    void requestActiveCallRefresh()
  }
}

export function renewActiveCallLease(): Promise<void> {
  const session = ownedSession()
  if (!session || !sessionCanRenewBrowserLease(session)) {
    return Promise.resolve()
  }
  if (callLeaseRenewal && callLeaseRenewalCallID === session.id) {
    return callLeaseRenewal
  }

  const callID = session.id
  const generation = ++callLeaseRenewalGeneration
  const operation = gateway
    .renewCallLease(callID)
    .then(() => undefined)
    .catch(error => {
      handleCallLeaseRenewalFailure(callID, error)
    })
    .finally(() => {
      if (callLeaseRenewalGeneration === generation) {
        callLeaseRenewal = undefined
        callLeaseRenewalCallID = ''
      }
    })
  callLeaseRenewalCallID = callID
  callLeaseRenewal = operation
  return operation
}

export async function retryActiveCallMedia(session: CallSession | null, trigger: 'foreground' | 'manual' = 'manual'): Promise<void> {
  if (!session || session.phase !== 'active' || !session.media_available) return
  if (ownedSession()?.id !== session.id) return
  try {
    await gateway.renewCallLease(session.id)
  } catch (error) {
    handleCallLeaseRenewalFailure(session.id, error)
    return
  }
  const latest = ownedSession()
  if (latest?.id !== session.id || latest.line_id !== session.line_id) return
  retryCallMedia(latest, trigger)
}

export function claimIncomingCallNotification(
  session: CallSession,
  claimed: Set<string>
): boolean {
  if (
    session.direction !== 'incoming' ||
    session.phase !== 'ringing' ||
    session.control_state !== 'available' ||
    !session.id
  ) {
    return false
  }
  if (claimed.has(session.id)) return false
  claimed.add(session.id)
  while (claimed.size > NOTIFIED_CALL_HISTORY_LIMIT) {
    const oldest = claimed.values().next().value
    if (!oldest) break
    claimed.delete(oldest)
  }
  return true
}

export function incomingCallRoute(): { name: 'calls' } {
  return { name: 'calls' }
}

function showIncomingCallNotification(session: CallSession): void {
  if (!activeRouter || !claimIncomingCallNotification(session, notifiedIncomingCallIDs) || !allowAlert(session.remote_number)) return

  const contact = contactForNumber(session.remote_number)
  const caller =
    session.display_name ||
    contact?.display_name ||
    displayPhoneNumber(session.remote_number, session.line_id)
  const line = lineForKey(session.line_id)
  const generation = runtimeGeneration
  showBrowserNotification({
    title: caller,
    body: line
      ? translate('runtime.incomingCallOnLine', { line: lineLabel(line) })
      : translate('runtime.incomingCall'),
    tag: `modemdeck-call-${session.id}`,
    onCallAction: async action => {
      if (generation !== runtimeGeneration) return
      await requestActiveCallRefresh()
      if (generation !== runtimeGeneration || !showActiveCallForLine(session.line_id, session.id)) return
      if (action === 'answer') await answerCall(session.id)
      else await rejectCall(session.id)
    },
    onClick: () => {
      if (generation !== runtimeGeneration) return
      window.focus()
      showActiveCallForLine(session.line_id, session.id)
      void activeRouter?.push(incomingCallRoute())
    }
  })
}

async function refreshActiveCallsOnce(): Promise<void> {
  const startedAtEpoch = mutationEpoch
  if (callState.syncStatus === 'idle') callState.syncStatus = 'loading'

  try {
    const snapshot = await gateway.getActiveCallSnapshot()
    if (!runtimeStarted || startedAtEpoch !== mutationEpoch) return

    reconcileActiveSnapshot(snapshot)
    callState.syncStatus = 'ready'
    callState.syncError = ''
  } catch (error) {
    if (!runtimeStarted || startedAtEpoch !== mutationEpoch) return
    const failure = requestError(error, translate('runtime.syncCallsFailed'))
    callState.syncStatus = failure.status === 403 ? 'forbidden' : 'error'
    callState.syncError = failure.message
  }
}

async function drainActiveCallRefreshes(): Promise<void> {
  while (runtimeStarted && activeCallRefreshRequested) {
    activeCallRefreshRequested = false
    await refreshActiveCallsOnce()
  }
}

export function refreshActiveCalls(): Promise<void> {
  if (!runtimeStarted) return Promise.resolve()
  activeCallRefreshRequested = true
  if (!activeCallRefreshLoop) {
    const loop = drainActiveCallRefreshes()
    activeCallRefreshLoop = loop.finally(() => {
      activeCallRefreshLoop = undefined
      if (runtimeStarted && activeCallRefreshRequested) void refreshActiveCalls()
    })
  }
  return activeCallRefreshLoop
}

async function finishCallMutation(): Promise<void> {
  callState.busy = false
  callState.pendingAction = ''
  callState.pendingDial = null
  if (!runtimeStarted || !deferredRuntimeCallRefresh) return
  deferredRuntimeCallRefresh = false
  await requestActiveCallRefresh()
}

// Shared by host modems and paired Nodes. SSE is the primary update path;
// an ongoing call also gets an authoritative read on the lease heartbeat.
export async function reconcileCallHeartbeat(): Promise<void> {
  if (!runtimeStarted) return
  void renewActiveCallLease()
  for (const held of callState.sessions) {
    if (held.held_by_me && held.phase === 'active') {
      void gateway.renewCallLease(held.id).catch(() => { /* The next snapshot reconciles expiry. */ })
    }
  }
  if (!runtimeStarted || callState.busy) return
  if (callState.sessions.length || callState.reservations.length) {
    await requestActiveCallRefresh()
  }
}

export function initializeCallRuntime(router?: Router): void {
  if (runtimeStarted) return
  runtimeStarted = true
  activeRouter = router
  callState.syncStatus = 'idle'
  callState.syncError = ''
  if (typeof window !== 'undefined') {
    callLeaseHeartbeatTimer = window.setInterval(() => {
      void reconcileCallHeartbeat()
    }, CALL_LEASE_HEARTBEAT_MS)
    window.addEventListener('online', resumeCallRuntime)
    window.addEventListener('pageshow', resumeCallRuntime)
  }
  if (typeof document !== 'undefined') {
    document.addEventListener('visibilitychange', resumeVisibleCallRuntime)
  }
  void refreshActiveCalls()
}

function resumeCallRuntime(): void {
  if (!runtimeStarted) return
  const generation = runtimeGeneration
  void renewActiveCallLease()
  void requestActiveCallRefresh().then(() => {
    if (!runtimeStarted || generation !== runtimeGeneration || callState.syncStatus !== 'ready') return
    const active = ownedSession()
    if (active && active.phase === 'active' && canRecoverCallMedia(active.id)) {
      void retryActiveCallMedia(active, 'foreground')
    }
  })
}

function resumeVisibleCallRuntime(): void {
  if (typeof document !== 'undefined' && document.visibilityState === 'visible') {
    resumeCallRuntime()
  }
}

export function requestActiveCallRefresh(): Promise<void> {
  return refreshActiveCalls()
}

export function shutdownCallRuntime(): void {
  handoffRuntime.reconcile?.(null)
  pendingActionObservation = null
  resetRedial()
  runtimeStarted = false
  runtimeGeneration += 1
  notifiedIncomingCallIDs.clear()
  clearEndedAndroidCalls([])
  activeCallRefreshRequested = false
  deferredRuntimeCallRefresh = false
  activeRouter = undefined
  mutationEpoch += 1
  callLeaseRenewalGeneration += 1
  callLeaseRenewal = undefined
  callLeaseRenewalCallID = ''
  if (callLeaseHeartbeatTimer !== undefined && typeof window !== 'undefined') {
    window.clearInterval(callLeaseHeartbeatTimer)
  }
  callLeaseHeartbeatTimer = undefined
  if (typeof window !== 'undefined') {
    window.removeEventListener('online', resumeCallRuntime)
    window.removeEventListener('pageshow', resumeCallRuntime)
  }
  if (typeof document !== 'undefined') {
    document.removeEventListener('visibilitychange', resumeVisibleCallRuntime)
  }
  syncCallSounds(null)
  shutdownCallMedia()
  syncCallRecording(null)
  callState.sessions = []
  callState.reservations = []
  callState.selectedCallID = ''
  callState.session = null
  callState.owned = false
  callState.dtmfDigits = ''
  callState.busy = false
  callState.pendingAction = ''
  callState.pendingDial = null
  callState.error = ''
  callState.errorStatus = 0
  callState.fraudGuard = false
  callState.syncStatus = 'idle'
  callState.syncError = ''
}

export async function dial(
  number: string,
  lineKey: string,
  recordingEnabled?: boolean
): Promise<boolean> {
  number = number.trim() || redialNumbers[lineKey] || ''
  if (!number) return false
  const redialEpoch = redialGeneration()
  const generation = runtimeGeneration
  const unavailable = capabilityReason('dial')
  if (unavailable) {
    callState.error = unavailable
    callState.errorStatus = 0
    return false
  }
  if (ownedSession() || handoff.stage === 'connecting' || handoff.stage === 'accepted') {
    callState.error = translate('runtime.callInProgress')
    callState.errorStatus = 409
    return false
  }
  if (lineIsOccupied(lineKey)) {
    callState.error = translate('calls.lineInUse')
    callState.errorStatus = 409
    return false
  }
  if (callState.busy) {
    callState.error = translate('runtime.dialPreparing')
    callState.errorStatus = 409
    return false
  }

  mutationEpoch += 1
  callState.busy = true
  callState.pendingAction = 'dial'
  callState.pendingDial = { lineID: lineKey, number }
  showCallSurface()
  callState.error = ''
  callState.errorStatus = 0
  callState.fraudGuard = false
  try {
    const session = await gateway.startCall(lineKey, number, recordingEnabled)
    if (generation !== runtimeGeneration) return false
    rememberDialedNumber(lineKey, number, redialEpoch)
    acceptSession(session)
    // A successful command also expands an already observed/minimized call.
    showCallSurface()
    closeDialer()
    return true
  } catch (error) {
    if (generation !== runtimeGeneration) return false
    if (error instanceof ApiError && error.code === 'fraud_guard') {
      callState.fraudGuard = true
      callState.error = ''
      callState.errorStatus = 403
      await requestActiveCallRefresh()
      return false
    }
    const failure = requestError(error, translate('runtime.dialFailed'))
    callState.error = failure.message
    callState.errorStatus = failure.status
    await requestActiveCallRefresh()
    return false
  } finally {
    if (generation === runtimeGeneration) await finishCallMutation()
  }
}

async function act(action: CallAction, expectedID?: string): Promise<void> {
  const id = callState.session?.id
  if (!id || callState.busy || (expectedID !== undefined && expectedID !== id)) return
  const target = callState.session
  if (!target || !isLiveCallSession(target) || target.phase === 'ending') return
  if (action !== 'hangup' && (
    target.control_state !== 'available' || target.phase !== 'ringing' ||
    target.direction !== 'incoming' || ownedSession()
  )) return
  if (action === 'hangup' && (!callState.owned || target.control_state !== 'owned')) {
    callState.error = translate('runtime.callOwnedElsewhere')
    callState.errorStatus = 409
    return
  }
  const previousSession = callState.session
  const generation = runtimeGeneration

  mutationEpoch += 1
  callState.busy = true
  callState.pendingAction = action
  pendingActionObservation = null
  callState.error = ''
  callState.errorStatus = 0
  syncCallSounds(null)
  try {
    await gateway.callAction(
      id,
      action,
      action === 'answer' ? preferredCallRecording(id) : undefined
    )
    if (generation !== runtimeGeneration) return
    if (action === 'answer' && previousSession && callState.session?.id === id) {
      acceptSession({
        ...previousSession,
        control_state: 'owned'
      })
    }
    await requestActiveCallRefresh()
  } catch (error) {
    if (generation !== runtimeGeneration) return
    const failure = requestError(error, translate('runtime.callActionFailed'))
    const awaitingObservation = failure.status === 503 &&
      failure.message.includes('accepted the call action but its state could not be observed')
    callState.error = awaitingObservation ? translate('runtime.callActionAwaitingStatus') : failure.message
    callState.errorStatus = failure.status
    if (awaitingObservation) pendingActionObservation = { id, action, message: callState.error }
    await requestActiveCallRefresh()
  } finally {
    if (generation === runtimeGeneration) await finishCallMutation()
  }
}

export function answerCall(expectedID?: string): Promise<void> {
  return act('answer', expectedID)
}

export function rejectCall(expectedID?: string): Promise<void> {
  return act('reject', expectedID)
}

export function hangupCall(expectedID?: string): Promise<void> {
  return act('hangup', expectedID)
}

export async function sendDTMF(digit: string): Promise<void> {
  const id = callState.session?.id
  if (
    !id ||
    !callState.owned ||
    callState.session?.phase !== 'active' ||
    callState.busy
  ) {
    return
  }

  const generation = runtimeGeneration
  callState.dtmfDigits += digit
  mutationEpoch += 1
  callState.busy = true
  callState.pendingAction = 'dtmf'
  callState.error = ''
  callState.errorStatus = 0
  try {
    await gateway.sendDTMF(id, digit)
  } catch (error) {
    if (generation !== runtimeGeneration) return
    const failure = requestError(error, translate('runtime.dtmfFailed'))
    callState.error = failure.message
    callState.errorStatus = failure.status
  } finally {
    if (generation === runtimeGeneration) await finishCallMutation()
  }
}

export function dismissCall(): void {
  if (callState.session && !TERMINAL_PHASES.has(callState.session.phase)) return
  const selectedCallID = callState.selectedCallID
  reconcileActiveSnapshot({
    calls: callState.sessions.filter(session => session.id !== selectedCallID),
    reservations: callState.reservations
  })
  callState.error = ''
  callState.errorStatus = 0
}
