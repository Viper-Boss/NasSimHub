import { ref, shallowReactive, watch } from 'vue'
import { sessionState } from '../../state/session'
import { resetOutgoingMessageScope } from '../../state/workspace'
import type { ReplyDraft } from './replyDrafts'
import { createSMSDispatches } from './smsDispatch'

// Keep SMS content in this tab's memory only. Reset on logout or permission
// changes even if the user is currently viewing a different page.
export const sessionReplies = shallowReactive(new Map<string, ReplyDraft>())
export const smsDispatches = createSMSDispatches()
export const smsSessionRevision = ref(0)
watch(
  () => JSON.stringify([sessionState.status, sessionState.userID, sessionState.role, [...sessionState.allowedLineIDs].sort()]),
  () => {
    resetOutgoingMessageScope()
    sessionReplies.clear()
    smsDispatches.clear()
    smsSessionRevision.value++
  },
  { flush: 'sync' }
)
