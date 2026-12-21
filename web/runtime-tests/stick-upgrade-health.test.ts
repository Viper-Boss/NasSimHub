import { expect, test } from 'vitest'
import { upgradeHealthy, watchStickUpgrade } from '../src/state/stickUpgradeHealth'

const sample = (n: number, version = 9) => ({
  version, registered: true, in_call: false, last_seen: new Date(n * 1000).toISOString(),
  diagnostics: { alerts: ['restart'] }
})
const watch = () => watchStickUpgrade(8, 9, sample(0).last_seen)

test('batch requires two distinct healthy observations after reconnect and re-registration', () => {
  const observe = watch()
  expect(observe(sample(1, 8))).toBe('waiting')
  expect(observe(sample(2))).toBe('first')
  expect(observe(sample(2))).toBe('waiting')
  observe()
  expect(observe(sample(3))).toBe('first')
  expect(observe({...sample(4), registered:false})).toBe('waiting')
  expect(observe(sample(5))).toBe('first')
  expect(observe(sample(6))).toBe('ready')
})

test('rollback, an unexpected version or a health failure stops the batch', () => {
  const observe = watch()
  observe(sample(1))
  observe()
  expect(observe(sample(2, 8))).toBe('rollback')
  expect(watch()(sample(1, 10))).toBe('rollback')
  expect(upgradeHealthy({in_call:false})).toBe(false)
  expect(watch()({...sample(1), in_call:true})).toBe('unhealthy')
  for(const alert of ['hot','space','data','storage_error']){
    expect(watch()({...sample(1), diagnostics:{alerts:[alert]}})).toBe('unhealthy')
  }
})
