import { beforeEach, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import messages from '../src/i18n/locales/en-US'
import SmsForwardPanel from '../src/components/settings/SmsForwardPanel.vue'
import { sessionState } from '../src/state/session'
import { getForwarderSettings, saveForwarderSettings, testForwarderChannel } from '../src/api/client'
import type { ForwarderChannel } from '../src/api/client'
import { ApiError } from '../src/api/types'
import { destinationURL, prepareForwarder } from '../src/components/settings/forwardingDestination'

vi.mock('../src/api/client', () => ({
  fixtureMode: false, getForwarderSettings: vi.fn(), saveForwarderSettings: vi.fn(), testForwarderChannel: vi.fn()
}))
vi.mock('../src/state/workspace', () => ({ loadTelegramUnits: vi.fn(), telegramResource: { status: 'ready', data: [] } }))
vi.mock('../src/state/session', () => ({ sessionState: { role: 'admin' } }))

const kept: ForwarderChannel = { id: 'keep', name: 'Office', type: 'webhook', enabled: true, events: ['sms'], config: { webhook_url: 'https://example.invalid/office' } }
beforeEach(() => {
  vi.clearAllMocks()
  sessionState.role = 'admin'
  vi.mocked(getForwarderSettings).mockResolvedValue({ settings: { revision: 7, forwarders: [kept] }, max_channels: 8, runtime_ready: true })
  vi.mocked(saveForwarderSettings).mockImplementation(async settings => ({ settings: { ...settings, revision: settings.revision + 1 }, runtime_ready: true }))
})

async function panel() {
  const wrapper = mount(SmsForwardPanel, { global: { plugins: [createI18n({ legacy: false, locale: 'en-US', messages: { 'en-US': messages } })] } })
  await flushPromises()
  return wrapper
}

it('saves only the edited destination and preserves the revision and other targets', async () => {
  const wrapper = await panel()
  await wrapper.get('.targets-head button').trigger('click')
  await wrapper.findAll('.provider-choices button').find(button => button.text().includes('DingTalk'))!.trigger('click')
  await wrapper.get('input[type=password]').setValue('sample_token')
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  const [request] = vi.mocked(saveForwarderSettings).mock.calls[0]!
  expect(request.revision).toBe(7)
  expect(request.forwarders[0]).toEqual(kept)
  expect(request.forwarders[1]).toMatchObject({ type: 'dingtalk', enabled: false, config: { webhook_url: 'https://oapi.dingtalk.com/robot/send?access_token=sample_token' } })
  expect(testForwarderChannel).not.toHaveBeenCalled()
  await wrapper.findAll('.target-row').find(button => button.text().includes('DingTalk'))!.trigger('click')
  await wrapper.get('.danger-button').trigger('click')
  expect(saveForwarderSettings).toHaveBeenCalledTimes(1)
  await wrapper.get('.danger-button').trigger('click')
  await flushPromises()
  expect(saveForwarderSettings).toHaveBeenLastCalledWith({ revision: 8, forwarders: [kept] })
})

it('keeps an edit on a revision conflict until the operator discards it and reloads', async () => {
  const wrapper = await panel()
  await wrapper.get('.target-row').trigger('click')
  vi.mocked(saveForwarderSettings).mockRejectedValueOnce(new Error('revision conflict'))
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(wrapper.get('[role=alert]').text()).toContain('revision conflict')
  expect(wrapper.get('input[maxlength]').element).toHaveProperty('value', 'Office')
  await wrapper.get('[role=alert] button').trigger('click')
  await flushPromises()
  expect(getForwarderSettings).toHaveBeenCalledTimes(2)
})

it('offers members only their Telegram targets and never reads gateway-wide settings', async () => {
  sessionState.role = 'member'
  const wrapper = await panel()
  expect(getForwarderSettings).not.toHaveBeenCalled()
  await wrapper.get('.targets-head button').trigger('click')
  expect(wrapper.findAll('.provider-choices button').map(button => button.text())).toEqual(['Telegram'])
})

it('keeps credentials out of the DOM and sends a synthetic test without saving or enabling', async () => {
  const wrapper = await panel()
  expect(wrapper.html()).not.toContain('example.invalid')
  await wrapper.get('.target-row').trigger('click')
  expect(wrapper.get('input[type=password]').element).toHaveProperty('value', '')
  await wrapper.get('.target-actions .secondary-button').trigger('click')
  await flushPromises()
  expect(testForwarderChannel).toHaveBeenCalledWith(kept)
  expect(saveForwarderSettings).not.toHaveBeenCalled()
  expect(wrapper.get('[role=status]').text()).toContain('confirm receipt')
  await wrapper.get('input[maxlength]').setValue('Changed')
  expect(wrapper.find('[role=status]').exists()).toBe(false)
  await wrapper.get('.targets-head button').trigger('click')
  expect(wrapper.get('.confirm').text()).toContain('Discard')
  await wrapper.get('.confirm .secondary-button').trigger('click')
  expect(wrapper.get('input[maxlength]').element).toHaveProperty('value', 'Changed')
})

it('shows the observed readiness separately from the enabled count and respects dynamic capacity', async () => {
  vi.mocked(getForwarderSettings).mockResolvedValueOnce({ settings: { revision: 7, forwarders: [kept] }, max_channels: 1, runtime_ready: false })
  const wrapper = await panel()
  expect(wrapper.get('.group-head').text()).toContain('Service not ready')
  expect(wrapper.get('.target-row').text()).toContain('Enabled in settings')
  expect(wrapper.get('.gateway-meta').text()).toContain('1 / 1')
  await wrapper.get('.targets-head button').trigger('click')
  expect(wrapper.findAll('.provider-choices button:disabled')).toHaveLength(7)
  const telegram = wrapper.get('.provider-choices button')
  expect(telegram.text()).toContain('Telegram')
  expect(telegram.attributes('disabled')).toBeUndefined()
})

it('uses the managed NKN identity, normalizes destinations and keeps forwarding off by default', async () => {
  const wrapper = await panel()
  await wrapper.get('.targets-head button').trigger('click')
  await wrapper.findAll('.provider-choices button').find(button => button.text().includes('NKN'))!.trigger('click')
  await wrapper.get('textarea').setValue(' , ; ')
  await wrapper.get('form').trigger('submit')
  expect(saveForwarderSettings).not.toHaveBeenCalled()
  expect(wrapper.get('[role=alert]').text()).toContain('destination address')
  await wrapper.get('textarea').setValue('one，two\none ; three')
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(vi.mocked(saveForwarderSettings).mock.calls[0]![0].forwarders[1]).toMatchObject({
    type: 'nkn', enabled: false, events: ['sms'],
    config: { credential_ref: 'HOMESIM_MANAGED_NKN', nkn_addresses: 'one,two,three' }
  })
  expect(testForwarderChannel).not.toHaveBeenCalled()
})

it('protects a stored signing key during edits and prevents an unsigned test', async () => {
  const signed: ForwarderChannel = { ...kept, type: 'dingtalk', config: { ...kept.config, secret_set: true } }
  vi.mocked(getForwarderSettings).mockResolvedValueOnce({ settings: { revision: 7, forwarders: [signed] }, max_channels: 8, runtime_ready: true })
  const wrapper = await panel()
  await wrapper.get('.target-row').trigger('click')
  expect(wrapper.get('.target-actions .secondary-button').attributes('disabled')).toBeDefined()
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(vi.mocked(saveForwarderSettings).mock.calls[0]![0].forwarders[0]).toEqual(signed)
  expect(testForwarderChannel).not.toHaveBeenCalled()
})

it('cancels deletion when editing and never sends an unconfirmed delete', async () => {
  const wrapper = await panel()
  await wrapper.get('.target-row').trigger('click')
  await wrapper.get('.targets-head button').trigger('click')
  expect(wrapper.find('form').exists()).toBe(false)
  await wrapper.get('.target-row').trigger('click')
  await wrapper.get('.danger-button').trigger('click')
  await wrapper.get('form').trigger('submit')
  expect(saveForwarderSettings).not.toHaveBeenCalled()
  await wrapper.get('input[maxlength]').setValue('New name')
  expect(wrapper.find('.confirm').exists()).toBe(false)
  await wrapper.get('.danger-button').trigger('click')
  await wrapper.get('.confirm .secondary-button').trigger('click')
  expect(saveForwarderSettings).not.toHaveBeenCalled()
})

it('does not replay unknown writes and withholds raw transport errors', async () => {
  const wrapper = await panel()
  await wrapper.get('.target-row').trigger('click')
  vi.mocked(testForwarderChannel).mockRejectedValueOnce(new ApiError('error from https://example.invalid/secret', 502))
  await wrapper.get('.target-actions .secondary-button').trigger('click')
  await flushPromises()
  expect(wrapper.text()).not.toContain('example.invalid')
  vi.mocked(saveForwarderSettings).mockRejectedValueOnce(new ApiError('timeout', 0, 'request_timeout'))
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(wrapper.get('[role=alert]').text()).toContain('Save result unknown')
  await wrapper.get('form').trigger('submit')
  expect(saveForwarderSettings).toHaveBeenCalledTimes(1)
})

it('rejects incompatible channel snapshots without overwriting them', async () => {
  vi.mocked(getForwarderSettings).mockResolvedValueOnce({ settings: { revision: 7, forwarders: [kept, kept] }, max_channels: 8, runtime_ready: true })
  const wrapper = await panel()
  expect(wrapper.get('[role=alert]').text()).toContain('Incompatible')
  await wrapper.get('.targets-head button').trigger('click')
  expect(wrapper.findAll('.provider-choices button:disabled')).toHaveLength(7)
  expect(saveForwarderSettings).not.toHaveBeenCalled()
})

it('validates byte limits, environment variable names and malformed endpoints', () => {
  const nkn: ForwarderChannel = { ...kept, type: 'nkn', config: { credential_ref: 'HOMESIM_NKN_SEED' } }
  expect(prepareForwarder({ ...kept, name: '界'.repeat(22) })).toEqual({ issue: 'name' })
  expect(prepareForwarder({ ...kept, name: '   ' })).toEqual({ issue: 'name' })
  expect(prepareForwarder({ ...nkn, config: { ...nkn.config, nkn_topic: 'x'.repeat(65) } })).toEqual({ issue: 'topic' })
  expect(prepareForwarder({ ...nkn, config: { ...nkn.config, nkn_addresses: 'y'.repeat(97) } })).toEqual({ issue: 'address' })
  expect(prepareForwarder({ ...nkn, config: { credential_ref: 'a'.repeat(64), nkn_topic: 'demo' } })).toEqual({ issue: 'credential' })
  for (const input of ['https:///example.invalid','https://@example.invalid','https://example.invalid/%z','https://example.invalid/\u0000']) {
    expect(destinationURL('webhook', input)).toBeNull()
  }
})
