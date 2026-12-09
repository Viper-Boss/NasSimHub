import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import test from 'node:test'
import { createI18n } from 'vue-i18n'
import { loadComponent, render, textOf } from './support/render-sfc.mjs'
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

test('USB device keeps its eight cards before the global cards, including with old firmware', async () => {
  const dashboard = await readFile(new URL('../src/views/DashboardView.vue', import.meta.url), 'utf8')
  const moduleSection = dashboard.indexOf('aria-labelledby="dashboard-lines-title"')
  const usbSection = dashboard.indexOf('aria-labelledby="dashboard-usb-title"')
  assert.ok(moduleSection >= 0 && moduleSection < usbSection && usbSection < dashboard.indexOf('<NetworkGlobeCard />'))

  const card = await loadComponent('components/RustSimHubUSBCard.vue')
  const plugins = [createI18n({ legacy: false, locale: 'zh-CN' })]
  const device = { device_key: 'bound', generation: 1, model: 'UFI003', bytes: 3 * 1024 ** 3, state: 'bound', line_status: 'absent' }
  const legacy = await render(card, { device }, plugins)
  assert.equal((legacy.match(/<h5[ >]/g) || []).length, 8)
  assert.match(textOf(legacy), /3\.00 GiB/)
  assert.match(textOf(legacy), /未插 SIM/)
  assert.match(textOf(legacy), /暂未收到完整运行数据/)
  assert.doesNotMatch(textOf(legacy), /0 B|0 °C/)

  const current = textOf(await render(card, { device: {
    ...device, line_status: 'ready',
    telemetry: { firmware_epoch: 139, voice_preference: 'nassimhub', system: { temperature_c: 42 }, wifi: { connected: true, ipv4: '192.0.2.9' }, sms_storage: {} },
  } }, plugins))
  assert.match(current, /固件版本\s+139/)
  assert.match(current, /42 °C/)
  assert.match(current, /192\.0\.2\.9/)
  assert.match(current, /通话模式偏好\s+NasSimHub USB/)
  assert.doesNotMatch(current, /暂未收到完整运行数据/)
})
