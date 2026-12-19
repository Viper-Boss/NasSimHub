import { expect, it, vi } from 'vitest'
import type { CallRecord, Message, MessageThread, Page } from '../src/api/types'
import { annualReport, readHistory, searchHistory, withTranscripts } from '../src/components/workspace/communicationHistory'
import { homeTime, localTimeInput, parseLocalSchedule } from '../src/components/workspace/communicationTime'

function page<T>(items: T[], cursor = ''): Page<T> {
  return { items, meta: { limit: 100, next_cursor: cursor, has_more: Boolean(cursor) } }
}

const thread: MessageThread = {
  key: 'conversation', line_id: 'sim-a', peer: '+12025550100', contact_name: 'Alice',
  last_message_id: '2', last_timestamp: '2026-03-01T17:03:00Z', favorite: false, unread_count: 1, marked_unread: false
}
const message: Message = {
  id: '2', line_id: thread.line_id, peer: thread.peer, content: 'newest',
  direction: 'incoming', type: 1, timestamp: thread.last_timestamp, status: 1, delivery_status: ''
}
const call: CallRecord = {
  id: 'a', line_id: 'sim-a', remote_number: thread.peer, direction: 'incoming', missed: false,
  started_at: '2026-04-02T06:00:00Z', read: true, duration_seconds: 98, favorite: false
}
function reader() {
  return {
    listThreads: vi.fn(async () => page([thread])),
    listMessages: vi.fn(async ({ cursor }: { cursor?: string }) => cursor
      ? page<Message>([message, { ...message, id: '1', content: 'archived CONTENT', timestamp: '2025-11-10T09:00:00Z' }])
      : page([message], 'older')),
    listCalls: vi.fn(async () => page([call, { ...call, id: 'b', missed: true, read: false, duration_seconds: 0 }]))
  }
}

it('searches all pages, normalizes phone searches and excludes transcriptions from annual totals', async () => {
  const db = reader()
  const rows = await readHistory(db, () => false, () => {})
  expect(rows).toHaveLength(4)
  expect(db.listMessages).toHaveBeenCalledTimes(2)
  expect(searchHistory(rows, 'content', 'message', '2025').map(row => row.id)).toEqual(['1'])
  expect(searchHistory(rows, '+1 (202) 555-0100', 'call', '2026')).toHaveLength(2)
  expect(searchHistory(rows, 'alice', 'message', '')).toHaveLength(2)
  const notes = withTranscripts(rows, [{ at: Date.parse(call.started_at), call: call.id, transcript: 'meeting', summary: 'Wednesday', source: 'recording' }])
  expect(searchHistory(notes, 'meeting', 'transcript', '2026')[0]).toMatchObject({ line: 'sim-a', call: 'a' })
  expect(searchHistory(notes, 'Wednesday', '', '')).toHaveLength(1)
  expect(annualReport(notes, 2026)).toMatchObject({ calls: 2, missed: 1, duration: 98, received: 1, sent: 0 })
  expect(annualReport(notes, 2025).received).toBe(1)
})

it('never presents partial reports after invalid cursor loops or cancellation', async () => {
  const db = reader()
  db.listMessages.mockResolvedValue(page([message], 'stuck'))
  await expect(readHistory(db, () => false, () => {})).rejects.toThrow('invalid-cursor')
  let canceled = false
  const other = reader()
  expect(await readHistory(other, () => canceled, () => { canceled = true })).toEqual([])
  expect(other.listThreads).not.toHaveBeenCalled()
})

it('uses the actual offset for a local delivery instant and rejects normalized dates', () => {
  const when = new Date(2026, 1, 19, 13, 25)
  expect(parseLocalSchedule(localTimeInput(when))).toBe(when.toISOString())
  expect(parseLocalSchedule('2026-02-30T11:00')).toBe('')
  expect(parseLocalSchedule('')).toBe('')
  expect(homeTime('invalid')).toBe('')
  if (when.getTimezoneOffset() === -480) expect(homeTime(when.toISOString())).toBe('')
  else expect(homeTime(when.toISOString())).toContain('2026')
})
