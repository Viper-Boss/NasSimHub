import { brandFor, type BrandIndex, type BrandRule } from './smsInsight'
// Portable, content-only snapshots. Never export internal hardware IDs, login
// data, read markers or forwarding metadata. HTML is a report, not an input.
export type ArchiveRecord = {
  line_id: string
  peer: string
  timestamp: string
  direction: 'incoming' | 'outgoing'
  content: string
}
export type LibraryView = 'inbox' | 'all' | 'facts' | 'vault' | 'junk' | 'archive'
export type LibraryRow = ArchiveRecord & {
  id: string
  expires?: string
  cluster?: string
  junk: boolean
  reason?: string
  details: {
    topics: string[]
    platform?: string
    amounts_fen?: number[]
    items?: { kind: string; value: string }[]
    code?: string
    purpose?: string
    lifetime_seconds?: number
    explicit_lifetime?: boolean
  }
}
export type RuleSettings = {
  allow: string[]
  block: string[]
  keywords: string[]
  promotions: boolean
  auto_clean: boolean
}
export type LibraryQuery = {
  view: LibraryView
  line_id: string
  keyword: string
  sender: string
  contact?: string
  topic: string
  purpose: string
  min: string
  max: string
  since: string
  before: string
}
export type LibraryPage = {
  brands?: BrandRule[]
  rows: LibraryRow[]
  rules: RuleSettings
  now: string
  next?: string
  scanned: number
  count: number
  duplicates: number
}
export type ExportKind = 'json' | 'csv' | 'html'
const columns = ['line_id', 'peer', 'timestamp', 'direction', 'content'] as const
const format = 'NasSimHub.SMS.1'
const encoder = new TextEncoder()
export function dayBoundary(day: string, end = false) {
  if (!day) return ''
  const value = new Date(day + 'T00:00:00')
  if (!/^\d{4}-\d{2}-\d{2}$/.test(day) || !Number.isFinite(value.valueOf())) throw new Error('date')
  if (end) value.setDate(value.getDate() + 1)
  return value.toISOString()
}
export function archiveFields(record: ArchiveRecord): ArchiveRecord {
  if (
    !record ||
    columns.some((c) => typeof record[c] !== 'string' || record[c].includes('\0')) ||
    !record.line_id.trim() ||
    !record.peer.trim() ||
    !['incoming', 'outgoing'].includes(record.direction) ||
    !Number.isFinite(Date.parse(record.timestamp)) ||
    encoder.encode(record.content).length > 65536
  )
    throw new Error('format')
  return {
    line_id: record.line_id,
    peer: record.peer,
    timestamp: record.timestamp,
    direction: record.direction,
    content: record.content,
  }
}
function escapeHTML(v: string) {
  return v
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&#39;')
}
// Quote every data cell as literal text, including leading zeroes, formula
// prefixes, embedded CRLF and an initial apostrophe. Reversed on re-import.
export function exportMessages(rows: ArchiveRecord[], kind: ExportKind, title: string) {
  const clean = rows.map(archiveFields)
  if (kind === 'json') return JSON.stringify({ format, records: clean }, null, 2)
  if (kind === 'csv')
    return (
      '\ufeff' +
      [
        columns.join(','),
        ...clean.map((row) =>
          columns.map((c) => '"' + "'" + row[c].replaceAll('"', '""') + '"').join(',')
        ),
      ].join('\r\n')
    )
  return (
    '<!doctype html><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src \'none\';style-src \'unsafe-inline\'"><meta name="viewport" content="width=device-width"><title>' +
    escapeHTML(title) +
    '</title>' +
    '<style>body{margin:5vw;font:16px/1.55 system-ui;color:#172939}table{width:100%;border-collapse:collapse}th,td{border-bottom:1px solid #ccd8de;text-align:left;padding:10px;vertical-align:top;white-space:pre-wrap;overflow-wrap:anywhere}th{background:#e5f4ff}td:last-child{width:48%}</style><h1>' +
    escapeHTML(title) +
    '</h1><table><thead><tr>' +
    columns.map((c) => '<th>' + c + '</th>').join('') +
    '</tr></thead><tbody>' +
    clean
      .map((row) => '<tr>' + columns.map((c) => '<td>' + escapeHTML(row[c]) + '</td>').join('') + '</tr>')
      .join('') +
    '</tbody></table>'
  )
}
function parseCSV(text: string): ArchiveRecord[] {
  const first = text.indexOf('\n')
  if (first < 0 || text.slice(0, first).trim() !== columns.join(',')) throw new Error('header')
  let offset = first + 1
  const rows: ArchiveRecord[] = []
  while (offset < text.length) {
    const row: Record<string, string> = {}
    for (const key of columns) {
      if (text[offset++] !== '"' || text[offset++] !== "'") throw new Error('cell')
      let val = ''
      for (;;) {
        const end = text.indexOf('"', offset)
        if (end < 0) throw new Error('csv')
        val += text.slice(offset, end)
        offset = end + 1
        if (text[offset] !== '"') break
        val += '"'
        offset++
      }
      row[key] = val
      if (key !== 'content' && text[offset++] !== ',') throw new Error('column')
    }
    if (text[offset] === '\r') offset++
    if (offset < text.length && text[offset++] !== '\n') throw new Error('row')
    rows.push(archiveFields(row as ArchiveRecord))
    if (rows.length > 25000) throw new Error('size')
  }
  return rows
}
export function importMessages(text: string): ArchiveRecord[] {
  text = text.replace(/^\ufeff/, '')
  if (encoder.encode(text).length > 32 * 1024 * 1024) throw new Error('size')
  if (text.startsWith('line_id,')) return parseCSV(text)
  const data = JSON.parse(text)
  if (data?.format !== format || !Array.isArray(data.records) || data.records.length > 25000)
    throw new Error('format')
  return data.records.map(archiveFields)
}
export function batches(records: ArchiveRecord[]) {
  const all: ArchiveRecord[][] = []
  let items: ArchiveRecord[] = [],
    bytes = 0
  for (const record of records) {
    const size = encoder.encode(JSON.stringify(record)).length + 1
    if (size > 1500000) throw new Error('size')
    if (items.length >= 250 || bytes + size > 1500000) {
      all.push(items)
      items = []
      bytes = 0
    }
    bytes += size
    items.push(record)
  }
  if (items.length) all.push(items)
  return all
}
export function countdown(expires: string | undefined, now: number) {
  const delta = Math.ceil((Date.parse(expires || '') - now) / 1000)
  if (!Number.isFinite(delta) || delta <= 0) return ''
  return Math.floor(delta / 60) + ':' + String(delta % 60).padStart(2, '0')
}
// Remove expired codes from the component's working set even if the
// user prefers to keep the platform and timestamp in the vault history.
// Return the original array between expirations to avoid regrouping each tick.
export function expireCodes(rows: LibraryRow[], now: number, clean: boolean) {
  let remaining: LibraryRow[] | undefined
  rows.forEach((row, index) => {
    if (countdown(row.expires, now)) {
      remaining?.push(row)
      return
    }
    if (!clean && !row.details.code) {
      remaining?.push(row)
      return
    }
    if (!remaining) remaining = rows.slice(0, index)
    if (!clean) {
      const details = { ...row.details }
      delete details.code
      remaining.push({ ...row, details })
    }
  })
  return remaining || rows
}
export function rowBrand(r: LibraryRow, rules?: BrandIndex) {
  return r.direction === 'incoming'
    ? brandFor(rules, r.line_id, r.peer, r.details.platform || '')
    : { name: '', edited: false }
}
export function groupMessages(rows: LibraryRow[], view: LibraryView, similar: boolean, brands?: BrandIndex) {
  const groups = new Map<string, [LibraryRow, ...LibraryRow[]]>()
  for (const r of rows) {
    const brand = brands && rowBrand(r, brands)
    const key =
      view === 'vault'
        ? brand?.name ? 'source:' + brand.name : brand?.edited ? 'id:' + r.id : 'source:' + (r.details.platform || r.peer)
        : brand?.name
          ? 'brand:' + brand.name
        : similar && r.cluster
          ? 'cluster:' + r.cluster
          : 'id:' + r.id
    const group = groups.get(key)
    if (group) group.push(r)
    else groups.set(key, [r])
  }
  return [...groups.values()]
}
