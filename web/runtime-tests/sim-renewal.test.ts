import { expect, it } from 'vitest'
import { assetCalendar, localDay, saveCard, emptyRecord, keepUntil, renew, validRenewals, warnings } from '../src/utils/simAssets'

it('keeps separate owner-set renewal dates, independent of incoming traffic', () => {
  const a = emptyRecord('a')
  const b = emptyRecord('b')
  a.keepDays = 30
  expect(validRenewals(a)).toBe(false)
  renew(a, '2028-02-01')
  expect(keepUntil(a)).toBe('2028-03-02')
  expect(warnings(a, 100, '2028-03-02', '2028-03-02')).toContain('keepLate')
  renew(a, '2028-03-02')
  renew(a, '2028-03-02')
  expect(a.renewals).toEqual(['2028-03-02', '2028-02-01'])
  expect(keepUntil(b)).toBe('')
  a.keepDays = null
  expect(keepUntil(a)).toBe('')
})

it('uses the gateway day even overseas and across clock changes', () => {
  const boundary = new Date('2028-02-29T16:00:00Z')
  expect(localDay(boundary, assetCalendar('Asia/Shanghai'))).toBe('2028-03-01')
  expect(localDay(boundary, assetCalendar('America/New_York'))).toBe('2028-02-29')
  const ny = assetCalendar('America/New_York')
  expect(localDay(new Date('2026-03-09T03:59:59Z'), ny)).toBe('2026-03-08')
  expect(localDay(new Date('2026-03-09T04:00:00Z'), ny)).toBe('2026-03-09')
  expect(() => assetCalendar('')).toThrow()
  expect(() => assetCalendar('bad-zone')).toThrow()
})

it('does not reorder alert labels when updating a SIM', () => {
  const original = [emptyRecord('a'), emptyRecord('b'), emptyRecord('c')]
  const updated = saveCard(original, { ...emptyRecord('b'), name: 'edited' })
  expect(updated.map(card => card.id)).toEqual(['a', 'b', 'c'])
  expect(updated[1]?.name).toBe('edited')
  expect(original[1]?.name).toBe('')
  expect(saveCard(updated, emptyRecord('d')).map(card => card.id)).toEqual(['a', 'b', 'c', 'd'])
})
