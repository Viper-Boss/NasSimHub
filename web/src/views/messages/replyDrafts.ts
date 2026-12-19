import { computed, reactive, type Ref } from 'vue'

// A caller may share a login-scoped cache between views. Thread identities
// already include the SIM. New-message forms get a separate compose slot.
export function useReplyDrafts(
  threadKey: Readonly<Ref<string>>,
  composing: Ref<boolean>,
  replies = reactive(new Map<string, string>()),
  composeKey?: Readonly<Ref<string>>
) {
  const draftKey = computed(() => composing.value ? composeKey?.value || '' : threadKey.value)
  const draft = computed({
    get: () => replies.get(draftKey.value) ?? '',
    set: (text: string) => {
      if (text) replies.set(draftKey.value, text)
      else replies.delete(draftKey.value)
    }
  })
  function discard(key: string) {
    replies.delete(key)
  }
  function snapshot() {
    const key = draftKey.value
    const text = draft.value
    return {
      unchanged: () => key === draftKey.value && text === draft.value,
      clearReply: () => {
        if (key && replies.get(key) === text) discard(key)
      }
    }
  }
  return { draft, discard, snapshot, replies }
}
