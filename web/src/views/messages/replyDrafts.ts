import { computed, shallowReactive, type Ref } from 'vue'
import type { LineIdentity } from '../../utils/lineIdentity'

export type DraftDestination = {
  recipient: string
  line: string
  identity?: LineIdentity
  confirmed?: boolean
}
export type ReplyDraft = { text: string; destination?: DraftDestination }

// A caller may share a login-scoped cache between views. Thread identities
// already include the SIM. New-message forms get a separate compose slot.
export function useReplyDrafts(
  threadKey: Readonly<Ref<string>>,
  composing: Ref<boolean>,
  replies = shallowReactive(new Map<string, ReplyDraft>()),
  composeKey?: Readonly<Ref<string>>,
  destination?: () => DraftDestination
) {
  const draftKey = computed(() => composing.value ? composeKey?.value || '' : threadKey.value)
  const record = computed(() => replies.get(draftKey.value))
  const draft = computed({
    get: () => record.value?.text ?? '',
    set: (text: string) => {
      if (text) replies.set(draftKey.value, { text, destination: record.value?.destination ?? destination?.() })
      else replies.delete(draftKey.value)
    }
  })
  function retarget(confirmed = false) {
    if (record.value && destination) {
      const before = record.value.destination
      const next = destination()
      // Editing a phone number cannot acknowledge a physical SIM change.
      if (!confirmed && before?.line === next.line && before.identity) {
        next.identity = before.identity
        next.confirmed = before.confirmed
      } else next.confirmed = confirmed
      replies.set(draftKey.value, { text: record.value.text, destination: next })
    }
  }
  function discard(key: string) {
    replies.delete(key)
  }
  function snapshot() {
    const key = draftKey.value
    // Compare the edit itself, not just its text. A user may change the
    // recipient, switch SIMs or retype the same message while a POST runs.
    const sent = record.value
    return {
      unchanged: () => key === draftKey.value && sent === record.value,
      clearReply: () => {
        if (sent && replies.get(key) === sent) discard(key)
      }
    }
  }
  return { draft, discard, snapshot, replies, record, retarget }
}
