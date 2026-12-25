import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { createI18n } from 'vue-i18n'

const api = vi.hoisted(() => ({
  loadDirect: vi.fn(), loadDirectMessages: vi.fn(), saveDirect: vi.fn(), startDirectPairing: vi.fn(),
  cancelDirectPairing: vi.fn(), saveDirectPeer: vi.fn(), removeDirectPeer: vi.fn(),
  readDirectMessages: vi.fn(), deleteDirectMessages: vi.fn()
}))
vi.mock('../src/api/direct', () => api)
import DirectPanel from '../src/components/settings/DirectPanel.vue'

const peer = {
  id: 'a', name: 'Office', check_code: '204 816', state: 'waiting', reason: 'nat', path: '', since: null, last_seen: null,
  relayed: false, ended: false, waiting: 3, share_sms: false, share_calls: false, line_ids: []
}
const status = (change = {}) => ({
  settings: { enabled: true, name: 'Home', listen_port: 47820, relay: false }, running: true, error: '',
  network: { dht: 'ok', nat: 'stable', ipv6: false, port: 47820, nkn: false }, pairing: null, peers: [{ ...peer }], ...change
})
async function open() {
  const page = mount(DirectPanel, { global: { plugins: [createI18n({ legacy: false, locale: 'en-US', messages: {} })] } })
  await flushPromises()
  return page
}
beforeEach(() => {
  vi.useFakeTimers()
  vi.resetAllMocks()
  api.loadDirect.mockResolvedValue(status())
  api.loadDirectMessages.mockResolvedValue({ messages: [], unread: 0 })
})
afterEach(() => { vi.useRealTimers() })

test('an unconnected NAS is never shown as connected, and says why', async () => {
  const page = await open()
  expect(page.get('article .state').text()).toBe('Not connected')
  expect(page.get('article .state').classes()).not.toContain('on')
  expect(page.text()).toContain('Neither router allows a direct link')
  expect(page.text()).toContain('3 waiting to be sent')
  api.loadDirect.mockResolvedValue(status({ peers: [{ ...peer, state: 'connected', path: 'ipv6', reason: '', waiting: 0 }] }))
  await vi.advanceTimersByTimeAsync(4000)
  expect(page.get('article .state.on').text()).toBe('Direct over IPv6')
  page.unmount()
})

test('unsaved choices survive the refresh, and only saved ones are sent', async () => {
  const page = await open()
  const boxes = page.findAll('article input[type=checkbox]')
  await boxes[0].setValue(true)
  await page.get('input[maxlength="40"]').setValue('Cabin')
  await vi.advanceTimersByTimeAsync(4000)
  expect((page.findAll('article input[type=checkbox]')[0].element as HTMLInputElement).checked).toBe(true)
  expect((page.get('input[maxlength="40"]').element as HTMLInputElement).value).toBe('Cabin')
  expect(api.saveDirectPeer).not.toHaveBeenCalled()
  api.saveDirectPeer.mockResolvedValue(status({ peers: [{ ...peer, share_sms: true }] }))
  await page.get('article .primary-button').trigger('click')
  await flushPromises()
  expect(api.saveDirectPeer).toHaveBeenCalledWith(expect.objectContaining({ id: 'a', share_sms: true, share_calls: false }))
  page.unmount()
})

test('pairing shows the code, and an unreachable network, until it ends', async () => {
  const page = await open()
  const pairing = { code: 'ABCD-EFGH-JKLM-NPQR', state: 'waiting', reason: 'no_dht', peer_id: '', expires_at: new Date(Date.now() + 540_000).toISOString() }
  api.startDirectPairing.mockResolvedValue(status({ pairing }))
  await page.findAll('button').find(button => button.text() === 'Create a code')!.trigger('click')
  await flushPromises()
  expect(page.get('output').text()).toBe(pairing.code)
  expect(page.text()).toContain('is unreachable and is retried')
  expect(page.text()).toContain('9 min left')
  api.loadDirect.mockResolvedValue(status({ pairing: { ...pairing, state: 'failed', reason: 'expired' } }))
  await vi.advanceTimersByTimeAsync(4000)
  expect(page.find('output').exists()).toBe(false)
  expect(page.get('[role=alert]').text()).toContain('Time ran out')
  page.unmount()
})

test('a failed change is reported and nothing claims to be saved', async () => {
  const page = await open()
  await page.get('input[type=number]').setValue(5000)
  api.saveDirect.mockRejectedValue(new Error('offline'))
  await page.get('form').trigger('submit')
  await flushPromises()
  expect(page.get('[role=alert]').text()).toBe('Not completed: offline')
  expect(page.find('.good').exists()).toBe(false)
  page.unmount()
})
