import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope, nextTick, type EffectScope } from 'vue'
import { flushPromises } from '@vue/test-utils'
import { countLines, countOf, itemKey, localInput, nextMorning, parsePage, refreshDelay, validReminder } from '../src/components/followups/model'
import { inspect, readClock, scope, update } from '../src/components/followups/api'
import { useBoard } from '../src/components/followups/useBoard'
import { useFeed } from '../src/components/followups/useFeed'
import { canReturnCall } from '../src/components/followups/presentation'

const { send } = vi.hoisted(() => ({ send: vi.fn() }))
vi.mock('../src/api/client', () => ({ fixtureMode: false, writeJSON: send }))
vi.mock('../src/state/session', async () => ({
  sessionState: (await import('vue')).reactive({
    userID: 'one', status: 'authenticated', role: 'member', allowedLineIDs: ['A','B']
  })
}))
vi.mock('../src/state/workspace', () => ({
  callsResource: { data: [] }, threadsResource: { data: [] },
  bootstrapResource: { data: { lines: [{ id: 'A', available: true }, { id: 'B' }] } },
  lineCanPlaceVoiceCall: (line: { available?: boolean }) => line.available === true,
  capabilityReason: () => ''
}))
import { sessionState } from '../src/state/session'

const row = {
  id: '42', revision: 2, line_id: 'A', kind: 'missed', bucket: 'open', timestamp_ms: 900,
  changed_ms: 0, due_ms: 0, unread: 0, peer: '+12025550120', contact: 'Fixture'
} as const
const page = {
  now_ms: 1000, next_ms: 0, rows: [row], total: 1, page: 0,
  counts: [{ line_id:'A', kind:'missed' as const, bucket:'open' as const, count:1 }]
}
let life: EffectScope
beforeEach(() => {
  life = effectScope()
  Object.assign(sessionState, { userID: 'one', allowedLineIDs: ['A','B'] })
  send.mockReset().mockResolvedValue(page)
})
afterEach(() => {
  life.stop()
  vi.useRealTimers()
})

describe('Personal communication follow-ups', () => {
  it('counts by bucket and SIM including historical and idle SIMs', () => {
    const counts = [...page.counts, { ...page.counts[0]!, line_id:'C', count:3 }]
    expect(countLines(counts,'open',['A','B'])).toEqual([{id:'A',total:1},{id:'B',total:0},{id:'C',total:3}])
    expect(countOf(counts,'open','C','message')).toBe(0)
    expect(countOf(counts,'done')).toBe(0)
  })
  it('rejects corrupt responses and draft substitutions', async () => {
    expect(() => parsePage({ ...page, rows:[{ ...row, revision: -1 }] })).toThrow()
    expect(() => parsePage({ ...page, rows: Array(33).fill(row) })).toThrow()
    await expect(inspect('message','42',new AbortController().signal)).rejects.toThrow()
    await expect(inspect('call','41',new AbortController().signal)).rejects.toThrow()
    expect((await inspect('call','42',new AbortController().signal)).row).toEqual(row)
    await expect(readClock(new AbortController().signal)).rejects.toThrow()
  })
  it('sends only IDs and revisions and checks the affected count', async () => {
    send.mockResolvedValueOnce({ updated: 1 })
    await update('schedule', [row], 12345)
    expect(send.mock.calls[0][2]).toEqual({action:'schedule',items:[{kind:'missed',id:'42',revision:2}],due_ms:12345})
    await expect(update('restore', [row])).rejects.toThrow()
  })
  it('allows a draft only for an available original SIM and phone number', () => {
    expect(canReturnCall(row)).toBe(true)
    for (const line_id of ['B','missing','']) expect(canReturnCall({ ...row,line_id })).toBe(false)
    expect(canReturnCall({ ...row,peer:'UNKNOWN' })).toBe(false)
    expect(canReturnCall({ ...row,kind:'message' })).toBe(false)
  })
  it('uses local calendar time and validates the server time horizon', () => {
    const now = new Date(2026,11,31,23,58).getTime()
    expect(localInput(nextMorning(now))).toBe('2027-01-01T09:00')
    expect(validReminder(now, now)).toBe(false)
    expect(validReminder(now + 31*86400_000, now)).toBe(true)
    expect(validReminder(now + 31*86400_000+1, now)).toBe(false)
    expect(refreshDelay(2000,1000,5000)).toBe(1150)
  })
  it('discards late reads from a previous filter and freezes a batch before submit', async () => {
    let reply!: (value: typeof page) => void
    send.mockReturnValueOnce(new Promise(resolve => { reply = resolve }))
    const board = life.run(() => useBoard())!
    board.filter({line_id:'A'})
    await flushPromises()
    reply({ ...page, rows:[],total:0 })
    await flushPromises()
    expect(board.rows.value).toEqual([row])
    board.toggleSelect()
    board.selectPage()
    expect(board.checked.value).toEqual([itemKey(row)])
    send.mockResolvedValueOnce({ updated: 1 })
    await board.save('done', board.selected.value)
    await flushPromises()
    expect(board.undo.value).toEqual([{kind:'missed',id:'42',revision:3}])
    expect(board.checked.value).toEqual([])
    expect(board.notice.value).toBe('completed')
    expect(board.loading.value).toBe(false)
  })
  it('clears records and open dialogs synchronously when line access changes', async () => {
    const board = life.run(() => useBoard())!
    await flushPromises()
    board.schedule(board.rows.value)
    const original = scope.value
    send.mockReturnValue(new Promise(() => {}))
    Object.assign(sessionState, {allowedLineIDs:['B']})
    expect(scope.value).not.toBe(original)
    expect(board.data.value).toBeNull()
    expect(board.scheduling.value).toEqual([])
    expect(board.counts.value).toEqual([])
  })
  it('never retries a stale write and never treats failed reads as zero tasks', async () => {
    const board = life.run(() => useBoard())!
    await flushPromises()
    send.mockRejectedValueOnce({status:409}).mockRejectedValueOnce(new Error('offline'))
    await board.save('done', [row])
    await flushPromises()
    expect(board.notice.value).toBe('stale')
    expect(board.undo.value).toEqual([])
    expect(board.error.value).toBe(true)
    expect(board.data.value).toBeNull()
    expect(send.mock.calls.map(call=>call[2].action)).toEqual(['list','done','list'])
  })
  it('renews at due time then stops on unmount', async () => {
    vi.useFakeTimers()
    const read = vi.fn().mockResolvedValue({ now_ms:1000, next_ms:3000 })
    life.run(() => useFeed(read, 60000))
    await nextTick()
    await vi.advanceTimersByTimeAsync(2149)
    expect(read).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(1)
    expect(read).toHaveBeenCalledTimes(2)
    life.stop()
    await vi.advanceTimersByTimeAsync(60001)
    expect(read).toHaveBeenCalledTimes(2)
  })
})
