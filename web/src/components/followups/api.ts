import { computed, ref } from 'vue'
import { fixtureMode, writeJSON } from '../../api/client'
import { sessionState } from '../../state/session'
import { isItem, parsePage, refs, type Action, type Filter, type Item, type Source } from './model'

const endpoint = '/api/v1/followups'
export const scope = computed(() => sessionState.status === 'authenticated' && !fixtureMode
  ? JSON.stringify([sessionState.userID, sessionState.role, sessionState.allowedLineIDs]) : '')
export const changes = ref(0)

async function request(body: object, signal?: AbortSignal) {
  if (!scope.value) throw new Error('No web session')
  return writeJSON(endpoint, 'POST', body, 200, signal)
}

export async function readQueue(signal: AbortSignal, filters?: Filter) {
  return parsePage(await request(filters ? { action: 'list', ...filters } : { action: 'summary' }, signal))
}

export async function inspect(kind: 'message' | 'call', id: string, signal: AbortSignal) {
  const data = await request({ action: 'inspect', items: [{ kind, id }] }, signal) as {
    rows: Item[]; now_ms: number
  }
  const row = data?.rows?.[0]
  if (!row || !isItem(row) || data.rows.length !== 1 || row.id !== id ||
      !Number.isSafeInteger(data.now_ms) || data.now_ms <= 0 ||
      (kind === 'call') !== (row.kind === 'call' || row.kind === 'missed')) {
    throw new Error('Invalid reminder source')
  }
  return { row, now: data.now_ms }
}

export async function readClock(signal: AbortSignal) {
  const data = await request({ action: 'clock' }, signal) as {
    now_ms: number; next_ms: number; latest_ms: number; due_count: number
  }
  if (![data.now_ms, data.next_ms, data.latest_ms, data.due_count]
    .every(value => Number.isSafeInteger(value) && value >= 0)) throw new Error('Invalid reminder clock')
  return data
}

export async function update(action: Action, rows: Source[], due = 0) {
  const account = scope.value
  const data = await request({ action, items: refs(rows), due_ms: due }) as { updated: number }
  if (data.updated !== rows.length) throw new Error('Incomplete follow-up update')
  if (account === scope.value) changes.value++
}
