import { afterEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { nextTick } from 'vue'
import RadioEvidence from '../src/components/RadioEvidence.vue'
import NodeStability from '../src/components/NodeStability.vue'
import BatchPolicyPanel from '../src/components/BatchPolicyPanel.vue'
import SelectControl from '../src/components/SelectControl.vue'
import type { Layers, SystemReport } from '../src/state/nodeStability'

const api = vi.hoisted(() => ({ writeJSON: vi.fn(), requestConfirmation: vi.fn() }))
vi.mock('../src/api/client', () => ({ writeJSON: api.writeJSON }))
vi.mock('../src/state/confirmation', () => ({ requestConfirmation: api.requestConfirmation }))
enableAutoUnmount(afterEach)
afterEach(() => {
  vi.resetAllMocks()
})
const i18n = (locale = 'zh-CN') => ({
  plugins: [createI18n({ legacy: false, locale, messages: {} })],
})
const nominal: Layers = {
  management: 'online',
  sim: 'ready',
  network: 'registered',
  sms: 'ready',
  voice: 'ready',
  ims: 'volte',
  score: 100,
}
const health: SystemReport = {
  schema: 1,
  age_seconds: 10,
  boot: 'ok',
  storage: 'ok',
  life_time_a: 1,
  life_time_b: 1,
  pre_eol: 1,
  free_mb: 100,
  write_mb: 0,
  read_only: false,
  io_errors: 0,
  last_shutdown: 'normal',
  shutdown_seconds: 2,
  blocked_unit: 'none',
  recovery: 'idle',
  attempts: 0,
  radio_boot: { reason: 'intentional', resets: 1, last: 37, recovery: 9 },
  previous_radio_boot: { reason: 'none', resets: 0 },
}

it('separates four simultaneous service states without inferring a call bearer or roaming consent', () => {
  const cases: Layers[] = [
    nominal,
    { ...nominal, registration: 'roaming', ims: 'unregistered', data_roaming_policy: 'allowed' },
    { ...nominal, network: 'searching', voice: 'waiting', sms: 'waiting', ims: 'unknown', score: 70 },
    {
      management: 'offline',
      sim: 'unknown',
      network: 'unknown',
      voice: 'unknown',
      sms: 'unknown',
      ims: 'unknown',
      score: null,
    },
  ]
  const cards = cases.map((layers) => mount(RadioEvidence, { props: { layers }, global: i18n() }))
  for (const card of cards) expect(card.findAll('.stages strong')).toHaveLength(6)
  expect(cards[0].text()).toContain('实际通话承载需在接通后核验')
  expect(cards[0].text()).toContain('未核验')
  expect(cards[1].text()).toContain('漫游中')
  expect(cards[1].get('.roaming-cost').text()).toContain('费用')
  expect(cards[2].findAll('.stages strong').map((s) => s.text())).toEqual([
    '在线',
    '就绪',
    '搜网中',
    '等待中',
    '等待中',
    '待确认',
  ])
  expect(cards[3].text()).not.toContain('健康分')
  expect(cards.every((card) => !card.text().includes('当前通话实测承载'))).toBe(true)
})

it('distinguishes a measured bearer, the previous boot and expired health samples', async () => {
  const diagnostics = {
    layers: { ...nominal, bearer: 'gsm', timeline: [{ name: 'reset', seconds: 37 }] },
    availability: { state: 'online', failures: 0, outage_seconds: 0 },
    system_health: health,
  }
  const view = mount(NodeStability, { props: { diagnostics, expanded: true }, global: i18n('en-US') })
  expect(view.text()).toContain('Observed call bearer · GSM')
  expect(view.text()).toContain('Previous boot')
  expect(view.text()).toContain('+37 s')
  await view.setProps({ diagnostics: { ...diagnostics, system_health: { ...health, age_seconds: 151 } } })
  expect(view.text()).not.toContain('Observed resets')
})

const device = (epoch = 4) => ({
  id: 'test',
  label: 'SIM A',
  epoch,
  available: true,
  policy: { sync_sms: true, send_sms: true, calls: true, forward_sms: false },
})
async function preview() {
  api.writeJSON.mockResolvedValue({ count: 1 })
  const view = mount(BatchPolicyPanel, {
    props: {
      items: [device(), { ...device(), id: 'other', label: 'SIM B', available: false }],
      endpoint: '/test',
      disabled: false,
    },
    global: i18n('en-US'),
  })
  const checks = view.findAll('.batch-device input')
  expect(checks[1].attributes('disabled')).toBeDefined()
  await checks[0].setValue(true)
  view.findAllComponents(SelectControl)[2].vm.$emit('update:modelValue', 'no')
  await nextTick()
  await view.get('.primary-button').trigger('click')
  await flushPromises()
  expect(api.writeJSON.mock.calls[0][2]).toMatchObject({
    action: 'batch_policy_preview',
    changes: [
      { id: 'test', line_epoch: 4, before: { calls: true }, after: { calls: false, forward_sms: false } },
    ],
  })
  expect(view.get('.primary-button').text()).toContain('Confirm changes')
  return view
}

it.each(['swap', 'stale', 'call'])(
  'discards pending batch confirmation after %s, even when the screen looks the same again',
  async (reason) => {
    const view = await preview()
    let accept!: (yes: boolean) => void
    api.requestConfirmation.mockImplementation(
      () =>
        new Promise<boolean>((resolve) => {
          accept = resolve
        })
    )
    await view.get('.primary-button').trigger('click')
    expect(api.requestConfirmation).toHaveBeenCalledOnce()
    const original = view.props('items')
    if (reason === 'stale') {
      await view.setProps({ disabled: true })
      await view.setProps({ disabled: false })
    } else {
      await view.setProps({
        items: [reason === 'swap' ? device(5) : { ...device(), available: false }, original[1]],
      })
      await view.setProps({ items: original })
    }
    accept(true)
    await flushPromises()
    expect(api.writeJSON).toHaveBeenCalledOnce()
    expect(view.get('.primary-button').text()).toContain('Check and preview')
  }
)

it('only submits the previewed delta, then refreshes without touching the other line', async () => {
  const view = await preview()
  api.requestConfirmation.mockResolvedValue(true)
  await view.get('.primary-button').trigger('click')
  await flushPromises()
  expect(api.writeJSON).toHaveBeenCalledTimes(2)
  expect(api.writeJSON.mock.calls[1][2]).toEqual({
    ...api.writeJSON.mock.calls[0][2],
    action: 'batch_policy_apply',
  })
  expect(view.emitted('refresh')).toHaveLength(1)
  expect(view.get('[role=status]').text()).toContain('Saved')
})
