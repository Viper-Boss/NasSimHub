import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { afterEach, expect, it, vi } from 'vitest'
import type { LineSummary } from '../src/api/types'
import TrafficLineCard from '../src/components/TrafficLineCard.vue'
import { alertScope, defaults, preferenceKey, readLimits, trafficWarnings, validLimits } from '../src/components/trafficAlerts'

const line = {id: 'alpha', iccid: 'rsh:demo:1'} as LineSummary
const month = {scope_kind: 'line' as const, scope_id: 'alpha', rx_bytes: 1023 * 1048576, tx_bytes: 1048576}
const limits = {...defaults(), enabled:true}
const rate = {rxBytesPerSecond: 1000000, txBytesPerSecond: 250000}

function sample(second: number, rx: number) {
  return {
    observedAt: new Date(second * 1000).toISOString(),
    runtime: {line_id: 'alpha', connected: true, interface: 'wwan0', addresses: [], dns: [], rx_bytes: rx, tx_bytes: 0, error: ''}
  }
}
function render() {
  return mount(TrafficLineCard, {
    props: {line, month, userId:'demo', fallback:'A', bootEpoch:'b', ...sample(1,0)},
    global: {plugins:[createI18n({legacy:false, locale:'en', missingWarn:false, fallbackWarn:false})]}
  })
}
const switchSelector = '.alerts input[type="checkbox"]'
afterEach(() => { localStorage.clear(); vi.unstubAllGlobals() })

it('uses an opaque, per-user and per-card preference, not the phone or modem label', async () => {
  for (const bad of ['', 'unknown', 'rsh:demo:0', 'rsh:demo:', '***4567']) {
    expect(alertScope('demo', {...line, iccid:bad})).toBe('')
  }
  expect(alertScope('demo', {...line, module_only:true})).toBe('')
  expect(alertScope('', line)).toBe('')
  const keys = await Promise.all([
    alertScope('demo', line), alertScope('member', line), alertScope('demo', {...line,iccid:'rsh:demo:2'}),
    alertScope('demo', {...line,id:'new'}), alertScope('demo', {...line,iccid:'8900000000000000012'})
  ].map(preferenceKey))
  expect(new Set(keys).size).toBe(5)
  keys.forEach(key => expect(key).toMatch(/^nsh\.traffic\.v1\.[a-f0-9]{64}$/))
  expect(alertScope('demo', {...line, phone_number:'1234'})).toBe(alertScope('demo', line))
})

it('ignores corrupted settings and rejects out of range thresholds', () => {
  for (const bad of ['{', 'null', '[]', '{"enabled":true}', '{"enabled":true,"monthMiB":"1","peakMbps":1}']) {
    localStorage.setItem('test', bad)
    expect(readLimits('test')).toEqual(defaults())
  }
  for (const n of [-1, 1.1, NaN, Infinity, 10000001]) expect(validLimits({...limits, peakMbps:n})).toBe(false)
  expect(validLimits({...limits, monthMiB:0, peakMbps:0})).toBe(false)
})

it('sums traffic in both directions and never treats missing or unrelated data as a measurement', () => {
  expect(trafficWarnings(limits, line.id, month, rate)).toEqual({month:true, peak:true})
  expect(trafficWarnings(limits, line.id, {...month, tx_bytes:0}, {...rate, txBytesPerSecond:0})).toEqual({month:false, peak:false})
  expect(trafficWarnings(defaults(), line.id, month, rate)).toEqual({month:false, peak:false})
  expect(trafficWarnings(limits, line.id)).toEqual({month:null, peak:null})
  for (const wrong of [{...month, scope_id:'other'}, {...month, scope_kind:'proxy' as const}, {...month, rx_bytes:-1}]) {
    expect(trafficWarnings(limits, line.id, wrong).month).toBeNull()
  }
  expect(trafficWarnings({...limits, peakMbps:0}, line.id, month, rate).peak).toBe(false)
})

it('isolates SIM changes even on the same stable line and never reuses an old sample', async () => {
  const view = render()
  const toggle = () => view.get<HTMLInputElement>(switchSelector)
  const ready = () => vi.waitFor(() => expect(toggle().element.disabled).toBe(false))
  try {
    await ready()
    expect(toggle().element.checked).toBe(false)
    await toggle().setValue(true)
    expect(view.text()).toContain('Monthly usage reached')
    expect(localStorage.length).toBe(1)
    expect(JSON.parse(localStorage.getItem(localStorage.key(0)!)!)).toEqual(limits)
    await view.setProps(sample(2, 2000000))
    expect(view.text()).toContain('Traffic reached')
    await view.setProps({stale:true})
    expect(view.text()).not.toContain('Traffic reached')
    await view.setProps({line:{...line, iccid:'rsh:demo:2'}, stale:false, ...sample(3, 5000000)})
    await ready()
    expect(toggle().element.checked).toBe(false)
    expect(view.find('[role="alert"]').exists()).toBe(false)
    await toggle().setValue(true)
    expect(view.text()).not.toContain('Traffic reached')
    await view.setProps({line, ...sample(4, 8000000), stale:true})
    await ready()
    expect(toggle().element.checked).toBe(true)
    expect(view.text()).toContain('Alerts paused')
    expect(view.find('[role="alert"]').exists()).toBe(false)
    await view.setProps({...sample(5, 12000000), stale:false})
    await view.setProps({...sample(6, 20000000), bootEpoch:'new'})
    expect(view.text()).not.toContain('Traffic reached')
    await toggle().setValue(false)
    expect(view.find('[role="alert"]').exists()).toBe(false)
    await view.setProps({userId:'other'})
    await ready()
    expect(toggle().element.checked).toBe(false)
  } finally { view.unmount() }
})

it('allows session-only settings if browser persistence is unavailable', async () => {
  vi.stubGlobal('crypto', {})
  const view = render()
  try {
    await vi.waitFor(() => expect(view.text()).toContain('Storage unavailable'))
    await view.get(switchSelector).setValue(true)
    await view.findAll('input[type=number]')[0]!.setValue('0')
    await view.get('form').trigger('submit')
    expect(view.text()).not.toContain('Monthly usage reached')
    expect(localStorage.length).toBe(0)
  } finally { view.unmount() }
})
