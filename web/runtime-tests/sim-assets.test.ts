import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { emptyRecord, emptyStation, parseCarrierText, scanAssets, validBook, warnings } from '../src/utils/simAssets'
import SimAssetCenter from '../src/components/SimAssetCenter.vue'
import { getHubData, putHubData } from '../src/api/hubExtras'
import { sessionState } from '../src/state/session'
import { gateway } from '../src/api/client'
import { releaseNodeFleet } from '../src/state/nodeFleet'

vi.mock('../src/api/client', () => ({ fixtureMode: false, gateway: {
  listThreads: vi.fn(), listCalls: vi.fn(), listMessages: vi.fn()
} }))
vi.mock('../src/state/session', () => ({ sessionState: { role: 'admin', status: 'authenticated', userID: 'demo' } }))
vi.mock('../src/api/hubExtras', () => ({ getHubData: vi.fn(), putHubData: vi.fn() }))
vi.mock('../src/state/workspace', () => ({
  refreshDeviceWorkspace: vi.fn(async () => {}),
  lineLabel: (line: {line_label: string}) => line.line_label,
  bootstrapResource: { status: 'ready', data: { line_catalog: [], lines: [{
    id: 'local', device_imei: 'modem', line_label: '主卡', state: 'registered', phone_number: '13800001234'
  }] } },
  devicesResource: { status: 'ready', data: [{ imei: 'modem', present: true, name: '模组 A' }] }
}))
vi.mock('../src/state/nodeFleet', () => ({
  acquireNodeFleet: vi.fn(), releaseNodeFleet: vi.fn(), refreshNodeFleet: vi.fn(),
  nodeFleetState: {status: 'ready', nodes: [
    { node_id: 'dev', display_name: '节点 A', online: false },
    { node_id: 'gone', display_name: '已移除', online: true, revoked: true }
  ] }
}))
const at = '2026-08-02T01:00:00Z'
const thread = { line_id: 'local', key: 'k', peer: '10086', last_timestamp: at }
const message = { ...thread, direction: 'incoming', timestamp: at, id: 'a', content: '话费余额 3.50 元，剩余流量 1 GB' }
const page = (items = [], next_cursor = '') => ({ items, meta: { has_more: !!next_cursor, next_cursor } })
enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.clearAllMocks()
  sessionState.role = 'admin'
  getHubData.mockResolvedValue({ value: { cards: [], stations: [] }, revision: 2 })
  putHubData.mockImplementation(async (_, value, revision) => ({ value, revision: revision + 1 }))
  gateway.listThreads.mockResolvedValue(page([thread]))
  gateway.listCalls.mockResolvedValue(page([]))
  gateway.listMessages.mockResolvedValue(page([message]))
})
async function open() {
  const wrapper = mount(SimAssetCenter, {
    global: { plugins: [createI18n({ legacy: false, locale: 'zh-CN' })], stubs: { teleport: true, transition: true } }
  })
  await flushPromises()
  return wrapper
}

it('extracts explicit amounts with units without treating totals, promotions or codes as balances', () => {
  expect(parseCarrierText('【中国移动】可用余额：１２．５０元，剩余国内通用流量512MB')).toEqual({ balance: 12.5, gb: .5 })
  expect(parseCarrierText('当前欠费为9.62元。套餐流量为80G，剩余37.1GB')).toEqual({ balance: -9.62, gb: 37.1 })
  expect(parseCarrierText('定向流量剩余20GB，通用流量剩余0MB，话费余额0元')).toEqual({ balance: 0, gb: 0 })
  for (const text of ['充值20元，已使用流量12GB', '可用余额不足10元', '流量剩余1GB以下', '验证码914411，余额5元', '定向流量剩余1G', '余额为100', '银行账户余额6元']) {
    expect(parseCarrierText(text)).toBeNull()
  }
})

it('tracks month-boundary expiry and low funds without assuming missing activity is old', () => {
  const card = { ...emptyRecord('manual:4'), expires: '2026-09-05', idleDays: 1 }
  expect(warnings(card, 0, '2026-08-30', '2026-08-31')).toEqual(['low', 'due', 'idle'])
  expect(warnings(card, undefined, '', '2026-09-06')).toEqual(['expired'])
  expect(warnings({ ...card, threshold: null, idleDays: null }, 0, '2026-07-31', '2026-08-03')).toEqual([])
})
it('checks paired coordinates and rejects duplicate keys', () => {
  const place = emptyStation('host')
  expect(validBook({ cards: [], stations: [{ ...place, lat: 0, lon: 0 }] })).toBe(true)
  expect(validBook({ cards: [], stations: [{ ...place, lat: 0 }] })).toBe(false)
  expect(validBook({ cards: [], stations: [{ ...place, lat: -91, lon: 100 }] })).toBe(false)
  expect(validBook({ cards: [], stations: [place, place] })).toBe(false)
})
it('only opens carrier threads, checks sender and SIM, deduplicates pages and counts completed calls', async () => {
  gateway.listThreads.mockResolvedValue(page([thread, { ...thread, key: 'friend', peer: '13900000000' }]))
  gateway.listMessages.mockResolvedValueOnce(page([message, { ...message, id: 'z', line_id: 'wrong' },
    { ...message, id: 'e', direction: 'outgoing' }, { ...message, id: 'b', peer: '10010' }], 'next'))
  gateway.listCalls.mockResolvedValue(page([{ missed: true, duration_seconds: 5, started_at: at, line_id: 'missed' },
    { duration_seconds: 1, started_at: at, line_id: 'answered' }]))
  const result = await scanAssets(gateway, () => false)
  expect(gateway.listMessages).toHaveBeenCalledTimes(2)
  expect(gateway.listMessages).toHaveBeenLastCalledWith(expect.objectContaining({ cursor: 'next', peer: '10086', line_id: 'local' }))
  expect(result.history.get('local')).toEqual([{ at, source: '10086', balance: 3.5, gb: 1 }])
  expect(result.lastDay.has('missed')).toBe(false)
  expect(result.lastDay.has('answered')).toBe(true)
  expect(result.partial).toBe(false)
})
it('flags truncated, looping and failed lookups, with no reads after cancellation', async () => {
  gateway.listThreads.mockResolvedValue(page([thread], 'stuck'))
  gateway.listCalls.mockRejectedValueOnce(new Error('offline'))
  expect((await scanAssets(gateway, () => false)).partial).toBe(true)
  await scanAssets(gateway, () => true)
  expect(gateway.listThreads).toHaveBeenCalledTimes(2)
})
it('shows recognized readings and submits manual numbers without copying the text to hub storage', async () => {
  const page = await open()
  expect(page.text()).toContain('主卡')
  expect(page.text()).toContain('余额偏低')
  expect(page.text()).toContain('¥3.50')
  expect(page.text()).not.toContain('13800001234')
  await page.get('.sim-meta button').trigger('click')
  expect(page.get('table').text()).toContain('10086')
  await page.get('.sim-summary .icon-button').trigger('click')
  await page.get('textarea').setValue('私密内容。余额4.2元，剩余流量12GB')
  await page.get('fieldset button[data-capture-reading]').trigger('click')
  await page.get('form').trigger('submit')
  await flushPromises()
  expect(putHubData).toHaveBeenCalledWith('sim-assets', { cards: [expect.objectContaining({ id: 'line:local', history: [
    expect.objectContaining({ gb: 12, balance: 4.2 })
  ] })], stations: [] }, 2)
  expect(JSON.stringify(putHubData.mock.calls)).not.toContain('私密内容')
  expect(page.text()).toContain('¥4.20')
})
it('marks only entered coordinates and never paints revoked or unmonitored devices online', async () => {
  const page = await open()
  await page.findAll('.sim-tabs button')[1].trigger('click')
  expect(page.text()).toContain('模组 A')
  expect(page.text()).toContain('节点 A')
  expect(page.text()).toContain('离线')
  expect(page.text()).not.toContain('已移除')
  expect(page.findAll('.sim-pin')).toHaveLength(0)
  await page.get('.primary-button').trigger('click')
  await page.get('[data-overlay-initial]').setValue('手录')
  const fields = page.findAll('input[type=number]')
  await fields[0].setValue('0')
  await page.get('form').trigger('submit')
  expect(putHubData).not.toHaveBeenCalled()
  await fields[1].setValue('0')
  await page.get('form').trigger('submit')
  await flushPromises()
  expect(page.get('.sim-pin').attributes('style')).toContain('left: 50%')
  expect(page.text()).toContain('未接入监控')
  page.unmount()
  expect(releaseNodeFleet).toHaveBeenCalledOnce()
})
it('denies member access and disables editing when hub data is unavailable', async () => {
  sessionState.role = 'member'
  const restricted = await open()
  expect(restricted.find('button').exists()).toBe(false)
  expect(gateway.listThreads).not.toHaveBeenCalled()
  expect(getHubData).not.toHaveBeenCalled()
  sessionState.role = 'admin'
  getHubData.mockRejectedValueOnce(new Error('failed'))
  const page = await open()
  expect(page.get('.primary-button').attributes('disabled')).toBeDefined()
})
