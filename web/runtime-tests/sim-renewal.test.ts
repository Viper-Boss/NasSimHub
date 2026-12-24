import { expect, it } from 'vitest'
import { emptyRecord, keepUntil, renew, validRenewals, warnings } from '../src/utils/simAssets'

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
