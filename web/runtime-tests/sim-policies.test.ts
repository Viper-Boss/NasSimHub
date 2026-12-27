import { it, expect } from 'vitest'
import { emptyRecord, moveProfile, validRouting } from '../src/utils/simAssets'
import { suggestLine } from '../src/utils/lineSuggestion'
import type { LineSummary } from '../src/api/types'

function line(id: string, state = 'home', signal = 55) {
  return {
    id,
    home_country_iso: 'US',
    registration_state_known: true,
    registration_state: state,
    signal_quality: signal,
    capabilities: { dial: true, media: true },
  } as LineSummary
}
const a = { ...emptyRecord('line:a'), backupLine: 'b' }
const b = {
  ...emptyRecord('line:b'),
  blockRoamingCalls: true,
  routeFrom: 22,
  routeTo: 7,
  preferredPrefixes: '+1202',
}
const dst = '+12025550123'
const rules = { cards: [a, b], selected: 'a', hour: 23, now: Date.now() }
it('only transfers a detached profile to an empty active line on confirmation', () => {
  const book = { cards: [a, b], stations: [] }
  const active = new Set(['line:c', 'line:a'])
  expect(moveProfile(book, a, 'line:c', active, true)).toBeNull()
  expect(moveProfile(book, b, 'line:a', active, true)).toBeNull()
  expect(moveProfile(book, b, 'line:c', active, false)).toBeNull()
  const next = moveProfile(book, b, 'line:c', active, true)
  expect(next?.cards.map((c) => c.id)).toEqual(['line:a', 'line:c'])
  expect(next?.cards[0].backupLine).toBe('c')
  expect(next?.cards[1].blockRoamingCalls).toBe(true)
  expect(a.backupLine).toBe('b')
  for (const bad of [
    { routeFrom: 7 },
    { routeTo: 25 },
    { preferredPrefixes: '+1,#' },
    { backupLine: 'b' },
  ]) {
    expect(validRouting({ ...b, ...bad })).toBe(false)
  }
})
it('ranks a prefix overnight, rejects blocked roaming and offers an explicit standby only when usable', () => {
  const lines = [line('a', 'home', 80), line('b')]
  expect(suggestLine(lines, new Set(), dst, rules)).toMatchObject({
    line: lines[1],
    timed: true,
    prefix: true,
    backup: false,
  })
  expect(suggestLine(lines, new Set(), dst, { ...rules, hour: 7 })?.line.id).toBe('a')
  expect(suggestLine(lines, new Set(['a']), dst, rules)).toMatchObject({ line: lines[1], backup: true })
  for (const status of ['roaming', 'registered', 'unknown', 'home-sms-only']) {
    expect(suggestLine([lines[0], line('b', status)], new Set(['a']), dst, rules)).toBeUndefined()
  }
  expect(suggestLine(lines, new Set(['a', 'b']), dst, rules)).toBeUndefined()
  expect(suggestLine([lines[1]], new Set(), '2025550123', rules)).toBeUndefined()
})
it('avoids old or future readings when ranking plans', () => {
  const lines = [line('a'), line('b')]
  for (const offset of [5, -3600, -86400 * 8]) {
    const at = new Date(rules.now + offset * 1000).toISOString()
    const choice = suggestLine(lines, new Set(), dst, {
      ...rules,
      hour: 12,
      cards: [{ ...a, history: [{ at, minutes: 20 }] }],
    })
    expect(choice?.line.id).toBe(offset === -3600 ? 'a' : undefined)
  }
})
