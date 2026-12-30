import { handoff, handoffRuntime, type Stage } from './handoffState'
export { handoff }
import { writeJSON } from '../api/client'
import type { CallSession } from '../api/types'
import { acceptHandoffMedia, callMediaState, shutdownCallMedia, syncCallMedia } from './callMedia'

// Keep the capability out of reactive state, DOM, URLs and persisted settings.
let ticket = ''
let generation = 0
let pollTimer: ReturnType<typeof setTimeout> | undefined

export function canRequestHandoff(session: CallSession | null): boolean {
  return session?.control_state === 'occupied' && session.phase === 'active' &&
    session.handoff_available === true
}

function request(id: string, action: 'create' | 'status' | 'cancel', token?: string, ready = false) {
  return writeJSON(`/api/v1/calls/${encodeURIComponent(id)}/handoff`, 'POST',
    { action, ...(token ? { ticket: token } : {}), ...(ready ? { ready: true } : {}) }, 200, undefined, 4000)
}

function reset(stage: Stage = 'idle'): void {
  generation++
  clearTimeout(pollTimer)
  if (ticket && handoff.stage !== 'accepted') {
    void request(handoff.id, 'cancel', ticket).catch(() => undefined)
  }
  if (handoff.stage === 'connecting' && callMediaState.callID === handoff.id) {
    shutdownCallMedia()
  }
  ticket = ''
  Object.assign(handoff, { stage, code: '', expiresAt: 0, id: stage === 'idle' ? '' : handoff.id })
}

export function cancelHandoff(id: string): void {
  if (id && handoff.id === id && handoff.stage !== 'accepted') reset()
}

// Preserve a provisional peer across occupied heartbeats. A server-owned
// snapshot can arrive before the final status reply, including after network loss.
export function reconcileHandoff(session: CallSession | null): boolean {
  if (!handoff.id) return false
  if (session?.id === handoff.id && session.phase === 'active') {
    if (session.control_state === 'owned' && ['connecting', 'accepted'].includes(handoff.stage)) {
      acceptHandoffMedia(session.id, ticket)
      handoff.stage = 'accepted'
    } else if (session.control_state === 'occupied') {
      if (handoff.stage === 'connecting' || handoff.stage === 'accepted') return true
      if (session.handoff_available || ticket) return false
    }
  }
  reset()
  return false
}

export async function createHandoff(
  session: CallSession | null, expectedID: string, refresh: () => Promise<void>
): Promise<void> {
  if (!canRequestHandoff(session) || session?.id !== expectedID ||
      !['idle', 'expired', 'failed'].includes(handoff.stage)) return
  reset()
  handoffRuntime.reconcile = reconcileHandoff
  const attempt = generation
  Object.assign(handoff, { id: expectedID, stage: 'creating' })
  try {
    const receipt = await request(expectedID, 'create') as Record<string, unknown>
    if (typeof receipt.ticket !== 'string' || !receipt.ticket.trim()) throw new Error()
    if (generation !== attempt) {
      void request(expectedID, 'cancel', receipt.ticket).catch(() => undefined)
      return
    }
    ticket = receipt.ticket
    const expiresAt = Date.parse(String(receipt.expires_at))
    if (session.assistant_takeover && receipt.state === 'invited' && Number.isFinite(expiresAt)) {
      Object.assign(handoff, { stage: 'invited', code: '', expiresAt })
      pollTimer = setTimeout(() => void poll(attempt, refresh), 350)
      return
    }
    if (receipt.state !== 'waiting' || typeof receipt.code !== 'string' ||
        !/^\d{6}$/.test(receipt.code) || !Number.isFinite(expiresAt)) throw new Error()
    Object.assign(handoff, { stage: 'waiting', code: receipt.code, expiresAt })
    pollTimer = setTimeout(() => void poll(attempt, refresh), 800)
  } catch {
    if (attempt === generation) reset('failed')
  }
}

export function receiveHandoff(session: CallSession | null, expectedID: string): void {
  if (!session || session.id !== expectedID || handoff.id !== expectedID ||
      session.phase !== 'active' || session.control_state !== 'occupied' ||
      handoff.stage !== 'invited' || !ticket) return
  if (Date.now() >= handoff.expiresAt) return reset('expired')
  handoff.stage = 'connecting'
  syncCallMedia(session, ticket)
}

async function poll(attempt: number, refresh: () => Promise<void>): Promise<void> {
  if (attempt !== generation) return
  if (handoff.stage === 'connecting' && callMediaState.status === 'error') return reset('failed')
  try {
    const ready = handoff.stage === 'connecting' && callMediaState.callID === handoff.id &&
      callMediaState.status === 'active' && callMediaState.inputRunning && !callMediaState.muted &&
      !callMediaState.playbackBlocked
    const receipt = await request(handoff.id, 'status', ticket, ready) as Record<string, unknown>
    if (attempt !== generation) return
    if (receipt.state === 'accepted' && handoff.stage === 'connecting') {
      handoff.stage = 'accepted'
      acceptHandoffMedia(handoff.id, ticket)
      await refresh()
      return
    }
    if (receipt.state === 'expired') return reset('expired')
    if (!['waiting', 'invited', 'connecting'].includes(String(receipt.state))) return reset('failed')
    const expiry = Date.parse(String(receipt.expires_at))
    if (Number.isFinite(expiry)) handoff.expiresAt = expiry
    if (receipt.state === 'invited' && handoff.stage === 'waiting') {
      handoff.stage = 'invited'
      handoff.code = ''
    }
  } catch {
    // Retry transient failures within the bounded ticket lifetime.
  }
  if (attempt !== generation) return
  if (Date.now() >= handoff.expiresAt) return reset('expired')
  pollTimer = setTimeout(() => void poll(attempt, refresh), handoff.stage === 'connecting' ? 350 : 800)
}
