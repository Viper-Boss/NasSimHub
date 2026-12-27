import { it, expect } from 'vitest'
import {
  expireCodes,
  archiveFields,
  batches,
  dayBoundary,
  exportMessages,
  importMessages,
  countdown,
  groupMessages,
  type ArchiveRecord,
  type LibraryRow,
} from '../src/utils/smsLibrary'
import { codeExpiry, liveCode } from '../src/utils/otpLifetime'
import { analyzeSms } from '../src/utils/smsInsight'

const time = '2026-01-03T01:30:00Z'
const sample: ArchiveRecord = {
  line_id: 'local-red',
  peer: '+0010',
  timestamp: time,
  direction: 'incoming',
  content: '=1+3,"<script>"\r\n行二',
}
it('round trips portable CSV and JSON without formula evaluation, hardware identifiers or active HTML', () => {
  const records = [
    sample,
    { ...sample, content: "'始\r\n,\nend" },
    { ...sample, content: '\t@cmd' },
    { ...sample, content: '<img src=x onerror="bad()">' },
    { ...sample, content: '' },
  ]
  const input = records.map((row) => ({ ...row, imsi: 'do-not-export', id: '91', token: 'secret' }))
  for (const kind of ['json', 'csv'] as const) {
    const out = exportMessages(input, kind, 'Title')
    expect(out).not.toContain('do-not-export')
    expect(out).not.toContain('secret')
    expect(importMessages(out)).toEqual(records)
  }
  expect(exportMessages(input, 'csv', '')).toContain('"\'=')
  const html = exportMessages(input, 'html', 'Title')
  expect(html).not.toContain('<img')
  expect(html).not.toContain('<script>')
  expect(html).toContain('default-src')
  expect(() => importMessages(html)).toThrow()
  expect(() => importMessages('line_id,peer,timestamp,direction,content\n"oops"')).toThrow()
  expect(() => importMessages('{"records":[]}')).toThrow()
  expect(() => archiveFields({ ...sample, direction: 'sent' } as unknown as ArchiveRecord)).toThrow()
  expect(batches(Array(501).fill(sample)).map((x) => x.length)).toEqual([250, 250, 1])
})
it('uses local calendar day boundaries and explicit or conservative OTP validity', () => {
  expect(new Date(dayBoundary('2026-01-02', true)).getDate()).toBe(3)
  expect(() => dayBoundary('not a date')).toThrow()
  const at = Date.parse(time)
  for (const [text, ttl] of [
    ['有效期2分钟', 120],
    ['验证码123456，60秒内有效', 60],
    ['登录验证码 02345', 300],
    ['请于15分钟后重试', 300],
    ['Your OTP expires in 5 minutes', 300],
  ] as const) {
    const end = codeExpiry(text, time)
    expect(end).toBe(at + ttl * 1000)
    expect(liveCode(end, time, at)).toBe(true)
    expect(liveCode(end, time, end)).toBe(false)
    expect(liveCode(end, time, at - 60000)).toBe(false)
    expect(countdown(new Date(end).toISOString(), end - 1)).toBe('0:01')
    expect(countdown(new Date(end).toISOString(), end)).toBe('')
  }
  expect(analyzeSms('航空出行信息 航班 MH0123').category).toBe('travel')
  expect(analyzeSms('异地登录提醒').category).toBe('security')
  expect(analyzeSms('支付成功').category).toBe('purchase')
})
it('groups by claim in the vault and only by a nonempty template for similar texts', () => {
  const row = (id: string, peer: string, platform: string, cluster?: string): LibraryRow => ({
    ...sample,
    id,
    peer,
    details: { platform, topics: [] },
    cluster,
    junk: false,
  })
  const rows = [
    row('1', 'A', 'Shop', 'a'),
    row('2', 'B', 'Shop'),
    row('3', 'C', 'Mail', 'a'),
    row('4', 'B', ''),
  ]
  expect(groupMessages(rows, 'vault', false).map((g) => g.length)).toEqual([2, 1, 1])
  expect(groupMessages(rows, 'all', false).length).toBe(4)
  expect(groupMessages(rows, 'junk', true).map((g) => g.length)).toEqual([2, 1, 1])
})

it('expires vault copies on resume without deleting the original SMS or reviving a code', () => {
  const active = {
    id: '1',
    expires: '2026-01-01T12:00:00Z',
    details: { code: '883344', platform: 'Example' },
  } as LibraryRow
  const now = Date.parse(active.expires!)
  const rows = [active]
  expect(expireCodes(rows, now - 1, true)).toBe(rows)
  const kept = expireCodes(rows, now, false)
  expect(kept[0]?.details).toEqual({ platform: 'Example' })
  expect(expireCodes(kept, now - 5000, false)[0]?.details.code).toBeUndefined()
  expect(expireCodes(rows, now + 600000, true)).toEqual([])
  expect(active.details.code).toBe('883344')
})
