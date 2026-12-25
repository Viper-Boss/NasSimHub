import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { RouterLinkStub } from '@vue/test-utils'
import CompanionPanel from '../src/components/CompanionPanel.vue'
import MobileEnrollmentPanel from '../src/components/MobileEnrollmentPanel.vue'
import ExternalAccessSettingsPanel from '../src/components/ExternalAccessSettingsPanel.vue'
import { createMobileEnrollment, gateway } from '../src/api/client'
import { sessionState } from '../src/state/session'
import { initializeCompanion } from '../src/state/companion'
import messages from '../src/i18n/locales/zh-CN'
import QRCode from 'qrcode'

vi.mock('../src/api/client', () => ({
  fixtureMode: false, createMobileEnrollment: vi.fn(),
  gateway: { getIOSPairing: vi.fn(), revokeIOSPairing: vi.fn() }
}))
vi.mock('../src/state/session', async () => ({
  sessionState: (await import('vue')).reactive({ role: 'admin', status: 'authenticated', iosPairingEnabled: true, userID: 'a' })
}))
vi.mock('../src/state/confirmation', () => ({ requestConfirmation: vi.fn(async () => true) }))
vi.mock('qrcode', () => ({ default: { toDataURL: vi.fn(async () => 'data:image/png;base64,AA==') } }))
vi.mock('../src/components/CloudflareOriginTLSSettings.vue', () => ({ default: { template: '<div />' } }))
vi.mock('../src/state/webPush', () => ({
  webPushState: { enabled: false, content: true, busy: '', problem: '', result: '' }, loadWebPush: vi.fn(),
  enableWebPush: vi.fn(), disableWebPush: vi.fn(), setWebPushContent: vi.fn(), testWebPush: vi.fn()
}))
enableAutoUnmount(afterEach)
afterEach(() => { vi.useRealTimers(); vi.unstubAllGlobals() })
beforeEach(() => {
  vi.clearAllMocks()
  vi.stubGlobal('isSecureContext', true)
  sessionState.role = 'admin'
  sessionState.iosPairingEnabled = true
})
function options() {
  return { global: {
    plugins: [createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': messages } })],
    stubs: { RouterLink: RouterLinkStub, teleport: true, transition: true }
  } }
}
it('offers only authorized navigation and never generates a credential on load', async () => {
  const page = mount(CompanionPanel, options())
  const links = () => page.findAllComponents(RouterLinkStub).map(link => link.props().to)
  expect(links()).toEqual(['/settings/security', '/settings/users', '/devices'])
  expect(page.findAll('.phone-methods button')).toHaveLength(2)
  expect(createMobileEnrollment).not.toHaveBeenCalled()
  expect(gateway.getIOSPairing).not.toHaveBeenCalled()
  sessionState.role = 'member'
  sessionState.iosPairingEnabled = false
  await flushPromises()
  expect(links()).toEqual(['/settings/security', '/devices'])
  expect(page.find('.phone-methods').exists()).toBe(false)
})
it('supports manual instructions and consumes each browser install prompt once', async () => {
  initializeCompanion()
  const page = mount(CompanionPanel, options())
  await page.get('.phone-controls button').trigger('click')
  expect(page.get('.phone-steps').text()).toContain('Safari')
  const prompt = vi.fn(async () => {})
  const offered = Object.assign(new Event('beforeinstallprompt', { cancelable: true }), {
    prompt, userChoice: Promise.resolve({ outcome: 'dismissed' })
  })
  window.dispatchEvent(offered)
  await flushPromises()
  expect(offered.defaultPrevented).toBe(true)
  await page.get('.phone-controls .primary-button').trigger('click')
  await flushPromises()
  expect(prompt).toHaveBeenCalledOnce()
  expect(page.find('.phone-controls .primary-button').exists()).toBe(false)
  window.dispatchEvent(new Event('appinstalled'))
  await flushPromises()
  expect(page.text()).toContain('已安装')
})
it('never shows expired invites or a code belonging to a previous address', async () => {
  const panel = mount(MobileEnrollmentPanel, options())
  const input = panel.get('input')
  const submit = () => panel.get('.primary-button').trigger('click')
  await input.setValue('https://nas.example/?q=private')
  await submit()
  expect(createMobileEnrollment).not.toHaveBeenCalled()
  await input.setValue('https://nas.example/')
  const payload = { type: 'nassimhub.mobile.enrollment', version: 1, invitation: 'invite', expires_at: new Date(0).toISOString() }
  createMobileEnrollment.mockResolvedValueOnce({ payload })
  await submit()
  await flushPromises()
  expect(QRCode.toDataURL).not.toHaveBeenCalled()
  createMobileEnrollment.mockResolvedValueOnce({ payload: { ...payload, expires_at: new Date(Date.now() + 300000).toISOString() } })
  await submit()
  await flushPromises()
  expect(createMobileEnrollment).toHaveBeenCalledWith('https://nas.example')
  expect(panel.find('img').exists()).toBe(true)
  await input.setValue('https://elsewhere.example')
  expect(panel.find('img').exists()).toBe(false)
})
it('does not restore a revoked device when an earlier status poll resolves late', async () => {
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
  const pairing = {
    allowed: true, availability: 'ready', has_credential: true, paired: true,
    server_urls: ['https://nas.example'], device_limit: 5,
    devices: [{ id: 'one', paired_at: '2026-09-01T12:00:00Z', device: { device_name: 'iPhone Test' } }]
  }
  let resolvePoll
  gateway.getIOSPairing.mockResolvedValueOnce({ pairing })
    .mockImplementationOnce(() => new Promise(resolve => { resolvePoll = resolve }))
  const panel = mount(ExternalAccessSettingsPanel, { ...options(), props: { mode: 'pairing' } })
  await flushPromises()
  expect(panel.text()).toContain('iPhone Test')
  await vi.advanceTimersByTimeAsync(15000)
  await panel.get('.ios-device-list .danger-button').trigger('click')
  await flushPromises()
  expect(gateway.revokeIOSPairing).toHaveBeenCalledWith('one')
  resolvePoll({ pairing })
  await flushPromises()
  expect(panel.text()).not.toContain('iPhone Test')
})

it('defers offline registration to phone setup and handles an untrusted certificate without blocking the UI', async () => {
  const register = vi.fn().mockRejectedValueOnce(new Error('certificate')).mockResolvedValue({})
  vi.stubEnv('PROD', true)
  vi.stubGlobal('isSecureContext', true)
  vi.stubGlobal('navigator', Object.create(navigator, { serviceWorker: { value: { register } } }))
  try {
    initializeCompanion()
    expect(register).not.toHaveBeenCalled()
    const first = mount(CompanionPanel, options())
    await flushPromises()
    expect(register).toHaveBeenCalledTimes(1)
    expect(first.text()).toContain('HTTPS 证书')
    first.unmount()
    const retry = mount(CompanionPanel, options())
    await flushPromises()
    expect(register).toHaveBeenCalledTimes(2)
    expect(retry.text()).not.toContain('HTTPS 证书')
    mount(CompanionPanel, options())
    expect(register).toHaveBeenCalledTimes(2)
  } finally {
    vi.unstubAllGlobals()
    vi.unstubAllEnvs()
  }
})
