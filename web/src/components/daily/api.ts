import { computed, shallowRef, watch } from 'vue'
import { fixtureMode, writeJSON } from '../../api/client'
import { sessionState } from '../../state/session'

export type Kind = 'contact' | 'sms' | 'call' | 'device' | 'recording' | 'chat' | 'missed' | 'offline' | 'upgrade' | 'system' | 'voicemail' | 'report'
export interface DailyRow {
  kind: Kind
  id: string
  line?: string
  at?: number
  title?: string
  detail?: string
  token?: string
  read?: boolean
}
export const account = computed(() => sessionState.status === 'authenticated'
  ? JSON.stringify([sessionState.userID, sessionState.role, sessionState.allowedLineIDs]) : '')

export async function daily(action: 'search' | 'notices' | 'activity', signal: AbortSignal, query = '', read?: string[]) {
  if (!account.value || fixtureMode) return []
  const res = await writeJSON('/api/v1/daily', 'POST', {action, query, read}, 200, signal) as {items: DailyRow[]}
  if (!Array.isArray(res?.items)) throw new Error('Invalid response')
  return res.items.filter(item => item && typeof item.kind === 'string' && typeof item.id === 'string' &&
    (!item.line || sessionState.role === 'admin' || sessionState.allowedLineIDs.includes(item.line)))
}

// Kept out of the URL, access log and browser storage.
export const chatJump = shallowRef<{scope:string; peer:string; id:string; at:number; term:string} | null>(null)
watch(account, () => { chatJump.value = null }, {flush:'sync'})
export function mostRecent(rows: DailyRow[]) {
  const latest = new Map<string, DailyRow>()
  for (const row of rows) {
    if (!row.line || !row.at || !['sms','call'].includes(row.kind)) continue
    if (row.at > (latest.get(row.line)?.at ?? 0)) latest.set(row.line, row)
  }
  return latest
}
export function filterNotices(rows: DailyRow[], kind: string, unread: boolean) {
  return rows.filter(row => (!kind || row.kind === kind) && (!unread || !row.read))
}
