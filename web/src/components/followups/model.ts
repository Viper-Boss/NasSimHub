import { localTimeInput } from '../workspace/communicationTime'

export const kinds = ['missed', 'message', 'failed', 'call'] as const
export type Kind = typeof kinds[number]
export const buckets = ['open', 'later', 'done'] as const
export type Bucket = typeof buckets[number]
export type Action = 'done' | 'later' | 'restore' | 'schedule'
export type Source = { kind: Kind; id: string; revision: number }
export interface Item extends Source {
  bucket: Bucket
  line_id: string
  peer: string
  contact: string
  unread: number
  timestamp_ms: number
  changed_ms: number
  due_ms: number
}
export type Count = { line_id: string; kind: Kind; bucket: Bucket; count: number }
export type Page = {
  now_ms: number
  next_ms: number
  counts: Count[]
  rows: Item[]
  page: number
  total: number
}
export type Filter = {
  line_id: string
  kind: Kind | ''
  bucket: Bucket
  page: number
  search: string
}
export const pageSize = 32
export const itemKey = (item: Source) => JSON.stringify([item.kind, item.id, item.revision])
export function refs(rows: Source[]): Source[] {
  return rows.map(({ kind, id, revision }) => ({ kind, id, revision }))
}

export function countOf(counts: Count[], bucket: Bucket, line = '', kind: Kind | '' = '') {
  return counts.reduce((sum, entry) =>
    entry.bucket === bucket && (!line || entry.line_id === line) && (!kind || entry.kind === kind)
      ? sum + entry.count : sum, 0)
}

export function countLines(counts: Count[], bucket: Bucket, lines: string[]) {
  const ids = new Set([...lines, ...counts.map(entry => entry.line_id)])
  return Array.from(ids, id => ({ id, total: countOf(counts, bucket, id) }))
}

export function nextMorning(now: number) {
  const day = new Date(now)
  day.setDate(day.getDate() + 1)
  day.setHours(9, 0, 0, 0)
  return day.getTime()
}

export function localInput(time: number) {
  return localTimeInput(new Date(time))
}

export function validReminder(due: number, now: number) {
  return Number.isSafeInteger(due) && due > now && due <= now + 31 * 86400_000
}

export function refreshDelay(next: number, now: number, fallback: number) {
  return next > now ? Math.min(fallback, Math.max(1000, next - now + 150)) : fallback
}

function integer(value: unknown) {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0
}

export function isItem(row: Item): boolean {
  return Boolean(row && kinds.includes(row.kind) && buckets.includes(row.bucket) && typeof row.id === 'string' && row.id &&
    typeof row.line_id === 'string' && row.line_id && typeof row.peer === 'string' &&
    typeof row.contact === 'string' && integer(row.revision) && integer(row.due_ms) &&
    integer(row.changed_ms) && Number.isSafeInteger(row.timestamp_ms) && integer(row.unread))
}

export function parsePage(input: unknown): Page {
  const result = input as Page
  if (!result || !integer(result.now_ms) || !integer(result.next_ms) ||
    !integer(result.page) || !integer(result.total) ||
    !Array.isArray(result.counts) || !result.counts.every(c => c &&
      typeof c.line_id === 'string' && c.line_id && kinds.includes(c.kind) &&
      buckets.includes(c.bucket) && integer(c.count)) ||
    !Array.isArray(result.rows) || result.rows.length > pageSize || !result.rows.every(isItem)) {
    throw new Error('Invalid follow-up response')
  }
  return result
}
