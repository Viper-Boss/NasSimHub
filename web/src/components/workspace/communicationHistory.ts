import type { ModemDeckGateway } from '../../api/gateway'
import type { Page } from '../../api/types'

export type HistoryRow = {
  type: 'message' | 'call' | 'transcript'
  call?: string
  thread?: string
  id: string
  peer: string
  name: string
  line: string
  date: number
  incoming: boolean
  content: string
  duration: number
  missed: boolean
  failed: boolean
}

type Reader = Pick<ModemDeckGateway, 'listCalls' | 'listMessages' | 'listThreads'>

// Only the signed-in gateway reads data. This routine never changes read flags.
// A partial scan must never turn into a misleading annual total.
export async function readHistory(reader: Reader, stale: () => boolean, progress: (count: number) => void) {
  const results: HistoryRow[] = []
  const seen = new Set<string>()
  const visited = new Set<string>()
  let characters = 0
  let requests = 0
  function add(row: HistoryRow) {
    const key = JSON.stringify([row.type, row.line, row.thread, row.id])
    if (seen.has(key)) return
    seen.add(key)
    if (!Number.isFinite(row.date)) throw new Error('invalid-date')
    characters += row.content.length
    if (results.length >= 100000 || characters > 20000000) throw new Error('history-limit')
    results.push(row)
  }
  async function pages<T>(get: (cursor?: string) => Promise<Page<T>>, take: (items: T[]) => void | Promise<void>) {
    const cursors = new Set<string>()
    let cursor: string | undefined
    while (!stale()) {
      if (++requests > 10000) throw new Error('history-limit')
      const page = await get(cursor)
      if (stale()) return
      await take(page.items)
      if (stale()) return
      progress(results.length)
      if (!page.meta.has_more) return
      cursor = page.meta.next_cursor
      if (!cursor || cursors.has(cursor)) throw new Error('invalid-cursor')
      cursors.add(cursor)
    }
  }
  await pages(cursor => reader.listCalls('all', { limit: 100, cursor }), calls => {
    for (const call of calls) add({
      type: 'call', id: call.id, line: call.line_id, peer: call.remote_number,
      name: call.display_name || '', date: Date.parse(call.started_at),
      incoming: call.direction === 'incoming', content: '', missed: call.missed,
      duration: Math.max(0, call.duration_seconds), failed: Boolean(call.failure_reason)
    })
  })
  await pages(cursor => reader.listThreads({ limit: 100, cursor }), async threads => {
    for (const thread of threads) {
      if (stale()) return
      if (visited.has(thread.key)) continue
      visited.add(thread.key)
      await pages(cursor => reader.listMessages({ line_id: thread.line_id, peer: thread.peer, cursor, limit: 100 }), items => {
        for (const sms of items) add({
          type: 'message', thread: thread.key, id: sms.id, line: sms.line_id, peer: sms.peer,
          name: thread.contact_name || '', date: Date.parse(sms.timestamp), incoming: sms.direction === 'incoming',
          content: sms.content, missed: false, duration: 0, failed: sms.delivery_status === 'failed'
        })
      })
    }
  })
  return stale() ? [] : results.sort((a, b) => b.date - a.date)
}

export function annualReport(rows: HistoryRow[], year: number) {
  const months = Array.from({ length: 12 }, () => ({ calls: 0, messages: 0 }))
  let received = 0, sent = 0, failed = 0, calls = 0, missed = 0, duration = 0
  for (const row of rows) {
    const date = new Date(row.date)
    if (date.getFullYear() !== year || row.type === 'transcript') continue
    const month = months[date.getMonth()]!
    if (row.type === 'call') {
      calls++
      month.calls++
      if (row.missed) missed++
      else duration += row.duration
    } else {
      month.messages++
      if (row.incoming) received++
      else if (row.failed) failed++
      else sent++
    }
  }
  return { months, received, sent, failed, calls, missed, duration }
}

export function searchHistory(rows: HistoryRow[], query: string, kind: string, year: string) {
  const needle = query.trim().toLocaleLowerCase()
  const digits = /^[+\d\s()-]+$/.test(needle) ? needle.replace(/\D/g, '') : ''
  return rows.filter(row => (!year || new Date(row.date).getFullYear() === Number(year)) &&
    (!kind || row.type === kind) && (!needle || row.name.toLocaleLowerCase().includes(needle) ||
      row.peer.toLocaleLowerCase().includes(needle) || (digits && row.peer.replace(/\D/g, '').includes(digits)) ||
      row.content.toLocaleLowerCase().includes(needle)))
}

export type TranscriptNote = { at: number; call: string; summary: string; transcript: string; source: string }

// Notes can outlive the call record. Never guess the SIM or caller for those.
export function withTranscripts(rows: HistoryRow[], notes: TranscriptNote[]): HistoryRow[] {
  const calls = new Map(rows.filter(row => row.type === 'call').map(row => [row.id, row]))
  const extra = notes.map((note, i): HistoryRow => {
    if (!Number.isFinite(new Date(note.at).getTime()) || typeof note.transcript !== 'string' || typeof note.summary !== 'string') {
      throw new Error('invalid-transcript')
    }
    const call = calls.get(note.call)
    return {
      type: 'transcript', call: call?.id, id: note.call + ':' + note.at + ':' + i,
      line: call?.line || '', peer: call?.peer || '', name: call?.name || '',
      date: note.at, incoming: call?.incoming || false,
      content: [note.summary, note.transcript].filter(Boolean).join('\n\n'),
      duration: 0, missed: false, failed: false
    }
  })
  return [...rows, ...extra].sort((a, b) => b.date - a.date)
}
