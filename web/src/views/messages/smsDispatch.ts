import { shallowReactive } from 'vue'
import { ApiError, type Message, type SendMessageInput } from '../../api/types'
import { formatPhoneNumber } from '../../utils/format'
import type { LineIdentity } from '../../utils/lineIdentity'

// Preserve short codes exactly. For ordinary numbers compare the international
// form so a formatted number and a reply to its thread share the same guard.
function peer(value: string, region: string) {
  const compact = value.trim().replace(/[\s().\-/]/g, '')
  if (/^\d{2,6}$/.test(compact)) return compact
  return formatPhoneNumber(compact, region, true).replace(/[\s().\-/]/g, '')
}

export function validSMSRecipient(value: string) {
  const number = value.trim()
  return [...number].length <= 64 && /^\+?[\d\p{Zs}().\-/]+$/u.test(number) &&
    /^\d{2,15}$/.test(number.replace(/\D/g, ''))
}

export function smsEnvelope(input: SendMessageInput, region = '') {
  const line = input.line_id.trim()
  const recipient = peer(input.to, region)
  const text = input.content.trim()
  return { key: JSON.stringify([line, recipient, text]), line, recipient, text, region }
}

type Envelope = ReturnType<typeof smsEnvelope>
export type SMSDispatch = Envelope & {
  id: string
  identity?: LineIdentity
  state: 'pending' | 'uncertain'
}

// A known request ID must agree. Older records without one are supporting
// evidence only and cannot override an exact receipt or clear a draft.
export function latestMatchingSMS(messages: Message[], target: Envelope & { id?: string }) {
  const matches = messages.filter(message =>
    message.direction === 'outgoing' && message.line_id === target.line &&
    (!target.id || !message.request_id || message.request_id === target.id) &&
    peer(message.peer, target.region) === target.recipient && message.content === target.text
  ).sort((a, b) => Date.parse(b.timestamp) - Date.parse(a.timestamp))
  return (target.id && matches.find(message => message.request_id === target.id)) || matches[0]
}

function definiteRejection(error: unknown) {
  return error instanceof ApiError &&
    ([400, 401, 403, 404, 405, 412, 413, 422, 429].includes(error.status) ||
      error.code === 'not_supported')
}

// Shared by the dashboard and the messages route, for one login in one tab.
// Only the unresolved sends stay in memory. A later response is allowed to
// settle only its own attempt, including after logout and rapid re-login.
export function createSMSDispatches() {
  const active = shallowReactive(new Map<string, SMSDispatch>())
  function close(attempt: SMSDispatch) {
    return active.get(attempt.key) === attempt && active.delete(attempt.key)
  }
  return {
    get: (target: Envelope) => active.get(target.key),
    clear: () => active.clear(),
    start(target: Envelope, identity?: LineIdentity, retry?: SMSDispatch): SMSDispatch | undefined {
      if (active.get(target.key) !== retry || retry?.state === 'pending') return
      const id = retry?.id ?? Array.from(crypto.getRandomValues(new Uint8Array(16)), byte =>
        byte.toString(16).padStart(2, '0')).join('')
      const attempt: SMSDispatch = { ...target, identity, id, state: 'pending' }
      active.set(target.key, attempt)
      return attempt
    },
    close,
    fail(attempt: SMSDispatch, error: unknown, retry?: SMSDispatch) {
      if (active.get(attempt.key) !== attempt) return
      // A rejection of a retry says nothing about the original submission.
      if (!retry && definiteRejection(error)) active.delete(attempt.key)
      else active.set(attempt.key, { ...attempt, state: 'uncertain' })
    }
  }
}
