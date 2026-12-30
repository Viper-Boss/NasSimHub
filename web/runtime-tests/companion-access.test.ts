import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import messages from '../src/i18n/locales/zh-CN'
import { gateway } from '../src/api/client'
import UserSettingsPanel from '../src/components/UserSettingsPanel.vue'
import SecuritySettingsPanel from '../src/components/SecuritySettingsPanel.vue'

vi.mock('../src/api/client', () => ({ API_ROOT: '/api/v1', fixtureMode: true, gateway: {
  listUsers: vi.fn(), revokeUserIOSPairing: vi.fn(), updateMember: vi.fn(), createMember: vi.fn(),
  listAccountSessions: vi.fn(), logoutAccountSession: vi.fn(), logoutOtherAccountSessions: vi.fn()
} }))
vi.mock('../src/state/session', () => ({ sessionState: { role: 'admin', userID: 'self' }, refreshSession: vi.fn() }))
vi.mock('../src/state/network', () => ({ resetNetworkState: vi.fn() }))
vi.mock('../src/state/workspace', () => ({
  bootstrapResource: { data: { lines: [], line_catalog: [] } }, loadContacts: vi.fn(), loadBootstrap: vi.fn()
}))
vi.mock('../src/state/confirmation', () => ({ requestConfirmation: vi.fn(async () => true) }))
vi.mock('../src/state/feedback', () => ({ showError: vi.fn(), showSuccess: vi.fn() }))
vi.mock('../src/components/AccountSecurityForm.vue', () => ({ default: { template: '<div />' } }))
enableAutoUnmount(afterEach)
const member = {
  id: 'family', role: 'member', username: 'member', enabled: true, line_ids: [],
  ios_pairing_enabled: true, ios_pairing_has_credential: true, ios_pairing_device_count: 1,
  ios_pairing_paired: true, revision: 1
}
beforeEach(() => {
  vi.clearAllMocks()
  gateway.listUsers.mockResolvedValue([member])
})
async function options(path: string) {
  const router = createRouter({ history: createMemoryHistory(), routes: [
    { path: '/settings/:section', name: 'settings', component: UserSettingsPanel }
  ] })
  await router.push(path)
  const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': messages } })
  return { global: { plugins: [router, i18n], stubs: { BaseAvatar: true, teleport: true, transition: true } } }
}

it('opens the family editor and revokes the selected member only after confirmation', async () => {
  const panel = mount(UserSettingsPanel, await options('/settings/users?user=family'))
  await flushPromises()
  await panel.get('.user-pairing-revoke').trigger('click')
  await flushPromises()
  expect(gateway.revokeUserIOSPairing).toHaveBeenCalledWith('family')
  expect(panel.find('.user-pairing-revoke').exists()).toBe(false)
  expect(gateway.updateMember).not.toHaveBeenCalled()
})
it('supports a new member with no inherited lines or mobile privileges by default', async () => {
  const panel = mount(UserSettingsPanel, await options('/settings/users?newUser=1'))
  await flushPromises()
  const fields = panel.findAll('.user-fields input')
  const password = 'x'.repeat(24)
  await fields[0].setValue('newmember')
  await fields[1].setValue(password)
  gateway.createMember.mockResolvedValueOnce({ ...member, username: 'newmember', id: 'new', ios_pairing_enabled: false })
  await panel.get('form').trigger('submit')
  await flushPromises()
  expect(gateway.createMember).toHaveBeenCalledWith({ username: 'newmember', password, line_ids: [], ios_pairing_enabled: false })
  expect(panel.find('.user-fields input[type=password]').exists()).toBe(false)
})
it('protects the current session and retains other sessions until the logout request succeeds', async () => {
  gateway.listAccountSessions.mockResolvedValue([
    { id: 'web', kind: 'web', current: true, created_at: '2026-09-01T10:00:00Z' },
    { id: 'phone', kind: 'ios', current: false, device: { device_name: 'Test iPhone' } }
  ])
  const panel = mount(SecuritySettingsPanel, await options('/settings/security'))
  await flushPromises()
  expect(panel.findAll('.account-sessions__logout')).toHaveLength(1)
  gateway.logoutAccountSession.mockRejectedValueOnce(new Error('unavailable'))
  await panel.get('.account-sessions__logout').trigger('click')
  await flushPromises()
  expect(panel.text()).toContain('Test iPhone')
  await panel.get('.account-sessions__logout').trigger('click')
  await flushPromises()
  expect(gateway.logoutAccountSession).toHaveBeenCalledWith('phone')
  expect(panel.text()).not.toContain('Test iPhone')
  expect(panel.find('.account-sessions__current').exists()).toBe(true)
})
