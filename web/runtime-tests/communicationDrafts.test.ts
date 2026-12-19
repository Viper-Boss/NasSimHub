import { expect, it } from 'vitest'
import { ref } from 'vue'
import { useReplyDrafts } from '../src/views/messages/replyDrafts'

it('keeps separate in-memory drafts per SIM conversation and compose form', () => {
  const key = ref('sim-1-peer')
  const composing = ref(false)
  const { draft, discard } = useReplyDrafts(key, composing)
  draft.value = 'first'
  key.value = 'sim-2-peer'
  expect(draft.value).toBe('')
  draft.value = 'second'
  composing.value = true
  expect(draft.value).toBe('')
  draft.value = 'new message'
  discard('')
  composing.value = false
  expect(draft.value).toBe('second')
  key.value = 'sim-1-peer'
  expect(draft.value).toBe('first')
  discard(key.value)
  expect(draft.value).toBe('')
})

it('does not erase more recent edits or the newly selected conversation on send completion', () => {
  const key = ref('first')
  const { draft, snapshot } = useReplyDrafts(key, ref(false))
  draft.value = 'queued'
  const sent = snapshot()
  draft.value = 'newer text'
  expect(sent.unchanged()).toBe(false)
  sent.clearReply()
  expect(draft.value).toBe('newer text')
  const second = snapshot()
  key.value = 'second'
  draft.value = 'newer text'
  expect(second.unchanged()).toBe(false)
  second.clearReply()
  expect(draft.value).toBe('newer text')
  key.value = 'first'
  expect(draft.value).toBe('')
})

it('restores text after page changes without mixing compose contexts and replies', () => {
  const key = ref('line1-alice')
  const composing = ref(true)
  const slot = ref('compose:alice')
  const first = useReplyDrafts(key, composing, undefined, slot)
  first.draft.value = 'remember'
  const later = useReplyDrafts(key, composing, first.replies, slot)
  expect(later.draft.value).toBe('remember')
  slot.value = 'compose:bob'
  expect(later.draft.value).toBe('')
  composing.value = false
  expect(later.draft.value).toBe('')
  first.replies.clear()
  slot.value = 'compose:alice'
  composing.value = true
  expect(later.draft.value).toBe('')
})
