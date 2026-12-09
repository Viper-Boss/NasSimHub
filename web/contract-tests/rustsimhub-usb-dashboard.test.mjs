import assert from 'node:assert/strict'
import test from 'node:test'
import {
  attachedRustSimHubUSB, monitorRustSimHubUSB, onlineRustSimHubUSB,
  rustSimHubUSB, scanRustSimHubUSB,
} from '../src/state/rustSimHubUSB.ts'

test('USB dashboard keeps installed sticks separate from SIM service readiness', async () => {
  const original = globalThis.fetch
  let fail = false
  let devices = [
    { device_key: 'bound', state: 'bound', line_status: 'absent', telemetry: { firmware_epoch: 139 } },
    { device_key: 'offline', state: 'offline' },
    { device_key: 'available', state: 'available' },
    { device_key: 'owned', state: 'owned_elsewhere' },
  ]
  globalThis.fetch = async (url, options) => {
    assert.equal(url, '/api/v1/nodes/rustsimhub-usb')
    assert.equal(options.credentials, 'same-origin')
    return fail ? new Response(null, { status: 503 }) : Response.json({ devices })
  }
  const stop = monitorRustSimHubUSB()
  try {
    await new Promise(resolve => setImmediate(resolve))
    assert.equal(rustSimHubUSB.reading, false)
    assert.equal(attachedRustSimHubUSB.value.length, 2)
    assert.equal(onlineRustSimHubUSB.value, 1)
    assert.equal(attachedRustSimHubUSB.value[0].line_status, 'absent')
    assert.equal(attachedRustSimHubUSB.value[0].telemetry.firmware_epoch, 139)
    fail = true
    await scanRustSimHubUSB()
    assert.equal(onlineRustSimHubUSB.value, 0)
    assert.equal(attachedRustSimHubUSB.value[0].state, 'unverified')
    assert.equal(attachedRustSimHubUSB.value[0].line_status, undefined)
    assert.equal(attachedRustSimHubUSB.value[0].telemetry, undefined)
    fail = false
    devices = [{ device_key: 'bound', state: 'bound', line_status: 'ready' }]
    await scanRustSimHubUSB()
    assert.equal(attachedRustSimHubUSB.value.length, 1)
    assert.equal(onlineRustSimHubUSB.value, 1)
    assert.equal(attachedRustSimHubUSB.value[0].telemetry, undefined)
  } finally {
    stop()
    globalThis.fetch = original
  }
  assert.equal(attachedRustSimHubUSB.value.length, 0)
})
