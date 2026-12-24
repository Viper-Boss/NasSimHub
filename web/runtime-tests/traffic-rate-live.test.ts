import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { afterEach, expect, it, vi } from 'vitest'
import type { LineSummary } from '../src/api/types'
import TrafficLineCard from '../src/components/TrafficLineCard.vue'

const runtime = {
  line_id: 'a', interface: 'wwan0', connected: true, addresses: [], dns: [],
  rx_bytes: 100, tx_bytes: 100, error: ''
}
function sample(second: number, rx: number) {
  return { observedAt: new Date(second * 1000).toISOString(), runtime: { ...runtime, rx_bytes: rx } }
}
function card() {
  vi.useFakeTimers()
  return mount(TrafficLineCard, {
    props: { line: { id: 'a' } as LineSummary, fallback: 'A', bootEpoch: 'boot', ...sample(1, 100) },
    global: { plugins: [createI18n({ legacy: false, locale: 'en', missingWarn: false, fallbackWarn: false })] }
  })
}
const rate = '.traffic-line-card__rate'
afterEach(() => vi.useRealTimers())

it('ignores replayed snapshots without hiding the rate or extending its lifetime', async () => {
  const view = card()
  await view.setProps(sample(2, 200))
  expect(view.get(rate).text()).toContain('800 bps')
  await vi.advanceTimersByTimeAsync(9000)
  await view.setProps(sample(2, 200))
  expect(view.get(rate).text()).toContain('800 bps')
  await vi.advanceTimersByTimeAsync(1000)
  expect(view.get(rate).text()).not.toContain('bps')
  await view.setProps(sample(14, 500))
  expect(view.get(rate).text()).not.toContain('bps')
  await view.setProps(sample(15, 500))
  expect(view.get(rate).text()).toContain('0 bps')
  view.unmount()
  expect(vi.getTimerCount()).toBe(0)
})

it('distinguishes a missing update from zero traffic and discards stale samples', async () => {
  const view = card()
  await view.setProps(sample(2, 200))
  await vi.advanceTimersByTimeAsync(10000)
  expect(view.get(rate).text()).not.toContain('bps')
  await view.setProps(sample(13, 300))
  await view.setProps(sample(14, 400))
  expect(view.get(rate).text()).toContain('800 bps')
  await view.setProps({ stale: true })
  expect(view.get(rate).text()).not.toContain('bps')
  await view.setProps({ stale: false, ...sample(15, 500) })
  expect(view.get(rate).text()).not.toContain('bps')
  view.unmount()
})

it('does not average across a suspended tab or a restarted modem', async () => {
  const view = card()
  await view.setProps(sample(31, 300))
  expect(view.get(rate).text()).not.toContain('bps')
  await view.setProps(sample(32, 400))
  expect(view.get(rate).text()).toContain('800 bps')
  await view.setProps({ bootEpoch: 'new', ...sample(33, 500) })
  expect(view.get(rate).text()).not.toContain('bps')
  await view.setProps(sample(34, 600))
  expect(view.get(rate).text()).toContain('800 bps')
  await view.setProps({ runtime: { ...runtime, connected: false } })
  expect(view.get(rate).text()).not.toContain('bps')
  view.unmount()
})
