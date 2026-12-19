import { reactive, watch } from 'vue'
import { sessionState } from '../../state/session'

// Keep SMS content in this tab's memory only. Reset on logout or permission
// changes even if the user is currently viewing a different page.
export const sessionReplies = reactive(new Map<string, string>())
export const composeDestinations = new Map<string, { recipient: string; line: string }>()
watch(
  () => JSON.stringify([sessionState.status, sessionState.userID, sessionState.role, [...sessionState.allowedLineIDs].sort()]),
  () => { sessionReplies.clear(); composeDestinations.clear() },
  { flush: 'sync' }
)
