import { test } from 'node:test'
import assert from 'node:assert/strict'
import { stableAlerts } from '../src/state/stableAlerts.ts'
import { readModuleRoutes } from '../src/state/moduleContacts.ts'

test('short flaps, missed pulls and sustained outage recovery', () => {
  const update = stableAlerts()
  assert.deepEqual(update({ hot: 1 }, 1).raised, [])
  assert.deepEqual(update({}, 20001).cleared, [])
  assert.deepEqual(update({ hot: 1 }, 40001).raised, [])
  assert.deepEqual(update({ hot: 1 }, 60001).raised, ['hot'])
  assert.deepEqual(update({ hot: 1 }, 80001).raised, [])
  assert.deepEqual(update({}, 200000).cleared, [])
  assert.deepEqual(update({}, 220000).cleared, ['hot'])
  assert.deepEqual(update({}, 240000).cleared, [])
})

test('loss of telemetry cannot resolve an alert or consume its eventual recovery', () => {
  const update = stableAlerts()
  const missing = new Set()
  const available = new Set(['hot'])
  update({ hot: 1 }, 1000, missing)
  assert.deepEqual(update({ hot: 1 }, 21000, missing).raised, ['hot'])
  update({ offline: 1 }, 41000, missing)
  const lost = update({ offline: 1 }, 61000, missing)
  assert.deepEqual(lost.cleared, [])
  assert.deepEqual(lost.active, { offline: 1 })
  assert.deepEqual(update({}, 81000, available).cleared, [])
  assert.deepEqual(update({}, 101000, available).cleared, ['hot'])
  assert.deepEqual(update({}, 121000, available).cleared, [])
})

test('authenticated management does not promote unavailable service to registered', () => {
  const layers = { management: 'online', network: 'checking', voice: 'waiting' }
  const v = readModuleRoutes(
    {
      devices: [
        {
          id: 'a',
          line_epoch: 4,
          online: false,
          registered: false,
          diagnostics: { availability: { state: 'retrying' }, layers },
        },
      ],
    },
    true
  ).get('a').vitals
  assert.equal(v.active, true)
  assert.equal(v.registered, false)
  assert.equal(v.stability.layers.voice, 'waiting')
})
