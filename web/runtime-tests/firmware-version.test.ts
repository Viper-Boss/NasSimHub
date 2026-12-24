import { expect, it } from 'vitest'
import { hubVersion, stickVersion, packageLabel } from '../src/firmwareVersion'

it('uses one major.iteration number for native, web, old and new sticks', () => {
  expect(hubVersion('v1.219.0')).toBe('1.219')
  expect(hubVersion('1.219')).toBe('1.219')
  expect(hubVersion('v1.219.0-rc.2')).toBe('1.219 (RC 2)')
  expect(hubVersion('v1.16.4')).toBe('v1.16.4')
  expect(hubVersion('v2.10.0')).toBe('2.10')
  expect(hubVersion('')).toBe('')
  expect(stickVersion(218)).toBe('1.218')
  expect(stickVersion(219)).toBe(hubVersion('v1.219.0'))
  expect(stickVersion(0)).toBe('—')
  expect(stickVersion(undefined)).toBe('—')
  expect(stickVersion(3.5)).toBe('—')
  expect(packageLabel('rustsimhub-ufi003-v02-218.rshapp','app-218')).toBe('ufi003-v02 · 1.218')
})
