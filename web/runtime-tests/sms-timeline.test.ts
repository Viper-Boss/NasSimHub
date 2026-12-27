import { expect, it } from 'vitest'
import { smsTimeline } from '../src/views/messages/smsTimeline'
import { previewPlan, type Policy } from '../src/api/forwarding'
import type { ForwarderChannel } from '../src/api/client'
it('shows only verified forwarding events in time order and never renders arbitrary status text', () => {
  const data = {
    direction: 'incoming',
    timeline: {
      received: '2026-01-01T00:00:00Z',
      gate: 'nas',
      gate_at: 1500,
      node: { confirmed: 1, failed: 1 },
      node_at: 1700,
    },
    dispatches: [
      {
        rule: 2,
        duplicates: 1,
        matched_at: 1510,
        last_duplicate: 2000,
        trace: [
          {
            started: 1600,
            number: 1,
            channel: 'private-url',
            reason: 'secret',
            result: 'fallback',
            finished: 1630,
          },
          {
            started: 1650,
            finished: 1690,
            channel: 'feishu',
            number: 2,
            backup: true,
            result: 'accepted',
          },
        ],
      },
    ],
  }
  const rows = smsTimeline(data, true, true)
  expect(rows.map((s) => s.at)).toEqual([
    1500,
    1510,
    1600,
    1630,
    1650,
    1690,
    1700,
    2000,
    Date.parse('2026-01-01T00:00:00Z'),
  ])
  expect(rows.map((s) => s.text).join()).toContain('备用')
  expect(rows.map((s) => s.text).join()).not.toMatch(/private|secret|已读/)
  expect(smsTimeline(data, false, true)).toEqual([])
  expect(smsTimeline({ ...data, direction: 'outgoing' }, true, true)).toEqual([])
})
it('identifies shadowed rules without fanning out or exposing sample fields', () => {
  const rule = {
    name: 'fallback',
    enabled: true,
    line_id: '',
    category: '',
    keyword: '',
    sender: '',
    target: 'one',
    backup: '',
    priority: false,
    action: 'notice',
  } as const
  const p: Policy = {
    revision: 1,
    unmatched: 'all',
    ttl_minutes: 60,
    rules: [{ ...rule, enabled: false }, { ...rule, keyword: 'payment' }, rule],
  }
  const report = previewPlan(p, { line_id: 'line', sender: 'private', content: 'Payment secret' }, [
    { id: 'one', enabled: true, events: ['sms'] } as ForwarderChannel,
  ])
  expect(report.rule).toBe(2)
  expect(report.targets).toEqual(['one'])
  expect(report.checks?.map((r) => r.decision)).toEqual(['disabled', 'match', 'shadowed'])
  expect(report.checks?.at(-1)?.repeated).toBe(true)
  expect(JSON.stringify(report)).not.toMatch(/private|secret/)
})

it('places stick retries before acceptance and does not present arbitrary targets', () => {
  const e = {
    direction: 'incoming',
    timeline: {
      gate: 'no_channel',
      gate_at: 1500,
      node_at: 9100,
      node: {
        confirmed: 1,
        first_queued: 2,
        last_requeued: 4,
        last_confirmed: 9,
        rule: 1,
        channel: 'bark',
      },
    },
  }
  const rows = smsTimeline(e, true, true)
  expect(rows.map((x) => x.at)).toEqual([1500, 2000, 4000, 9000, 9100])
  expect(rows[1].text).toContain('BARK')
  expect(rows[1].text).toContain('命中规则 1')
  expect(rows[2].text).toContain('重新入队')
  e.timeline.node.channel = 'private-target'
  expect(JSON.stringify(smsTimeline(e, true, false))).not.toContain('private-target')
})
