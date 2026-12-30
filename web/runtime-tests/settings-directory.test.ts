import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { createI18n } from 'vue-i18n'
import messages from '../src/i18n/locales/zh-CN'
import SettingsView from '../src/views/SettingsView.vue'
import { settingsParentRoute } from '../src/components/settings/settingsNavigation'
import { sessionState } from '../src/state/session'
import { nknUnlockState } from '../src/state/nknUnlock'
import { loadNetwork } from '../src/state/network'
import { refreshDeviceWorkspace } from '../src/state/workspace'
import { loadDeviceConfiguration } from '../src/state/deviceConfiguration'

vi.mock('../src/api/client', () => ({ fixtureMode: false }))
vi.mock('../src/state/session', () => ({
  sessionState: { role: 'admin', iosPairingEnabled: false, username: 'test' },
  logout: vi.fn()
}))
vi.mock('../src/state/workspace', () => ({
  refreshDeviceWorkspace: vi.fn(), loadBootstrap: vi.fn(), bootstrapResource: {}, devicesResource: {}
}))
vi.mock('../src/state/network', () => ({ loadNetwork: vi.fn(), networkState: {} }))
vi.mock('../src/state/deviceConfiguration', () => ({
  loadDeviceConfiguration: vi.fn(), deviceConfigurationState: { selectedLineID: 'active-line' },
  deviceConfigurationResource: () => ({ error: '' })
}))

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.clearAllMocks()
  sessionState.role = 'admin'
  nknUnlockState.unlocked = false
})

async function directory(path = '/settings', mobile = false) {
  const media = window.matchMedia('(max-width: 860px)')
  vi.spyOn(media, 'matches', 'get').mockReturnValue(mobile)
  vi.spyOn(window, 'matchMedia').mockReturnValue(media)
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/devices', name: 'device-home', component: SettingsView },
      {
        name: 'settings', path: '/settings/:section?', component: SettingsView,
        alias: ['/network/:section?', '/communication/:section?', '/devices/:section?']
      }
    ]
  })
  await router.push(path)
  const wrapper = mount(SettingsView, {
    global: {
      plugins: [router, createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': messages } })],
      stubs: { SettingsAsyncBoundary: true }
    }
  })
  await flushPromises()
  return { wrapper, router }
}

it('shows each permitted entry once, filters by level and searches scope plus setting aliases', async () => {
  const { wrapper } = await directory()
  const list = () => wrapper.findAll('.settings-groups a')
  const links = list().map(a => a.attributes('href'))
  expect(new Set(links).size).toEqual(links.length)
  const levels = wrapper.findAll('.settings-levels button')
  await levels[1]!.trigger('click')
  const basic = list().map(a => a.attributes('href'))
  expect(basic).toContain('/settings/preferences')
  expect(basic).not.toContain('/settings/users')
  const search = wrapper.get('input[type=search]')
  await search.setValue('OLED 当前账号')
  expect(list()).toHaveLength(1)
  expect(list()[0]!.text()).toContain('本机浏览器')
  await levels[2]!.trigger('click')
  expect(list()).toHaveLength(0)
  await search.setValue('全局 分机')
  expect(list().some(item => item.attributes('href')?.startsWith('/devices/sip'))).toBe(true)
  await search.setValue('')
  const advanced = list().map(a => a.attributes('href'))
  expect(advanced).toContain('/settings/users')
  expect(advanced.length + basic.length).toBe(links.length)
  expect(advanced.some(href => basic.includes(href))).toBe(false)
})

it('searches all visible groups, normalizes keywords and returns to settings from a shortcut', async () => {
  const { wrapper, router } = await directory()
  const search = wrapper.get('input[type=search]')
  await search.setValue('   ')
  expect(wrapper.findAll('.settings-groups section')).toHaveLength(6)
  await search.setValue('  ＳＭＳ   转发 ')
  expect(wrapper.findAll('.settings-groups a')).toHaveLength(1)
  await search.trigger('keydown.enter')
  await flushPromises()
  expect(router.currentRoute.value.fullPath).toBe('/communication/forwarding?from=settings')
  await wrapper.get('.section-back').trigger('click')
  await flushPromises()
  expect(router.currentRoute.value.path).toBe('/settings')
  expect(settingsParentRoute('forwarding', 'messages')).toMatchObject({ name: 'messages' })
  expect(settingsParentRoute('audio', 'recordings')).toMatchObject({ name: 'recordings' })
  expect(settingsParentRoute('connectivity', undefined)).toMatchObject({ name: 'traffic' })
})

it('does not reveal restricted or locked sections through search or a direct route', async () => {
  sessionState.role = 'member'
  const { wrapper, router } = await directory('/settings/users')
  expect(router.currentRoute.value.path).toBe('/settings')
  nknUnlockState.unlocked = true
  const search = wrapper.get('input[type=search]')
  for (const term of ['users', 'nkn', 'wireguard', 'AirSIM', 'DHT']) {
    await search.setValue(term)
    expect(wrapper.findAll('.settings-groups a')).toHaveLength(0)
  }
  await search.trigger('keydown.esc')
  expect(wrapper.findAll('.settings-groups a')).toHaveLength(6)
})

it('opens a phone directory without loading the hidden preferences pane', async () => {
  const { wrapper, router } = await directory('/settings', true)
  expect(wrapper.find('.settings-detail-pane').exists()).toBe(false)
  await wrapper.get('a[href="/settings/security"]').trigger('click')
  await flushPromises()
  expect(router.currentRoute.value.path).toBe('/settings/security')
  expect(wrapper.find('.settings-detail-pane').exists()).toBe(true)
  expect(wrapper.get('.settings-navigation').attributes('style')).toContain('display: none')
})

it('refreshes current device data and returns one level at a time', async () => {
  const { wrapper, router } = await directory('/devices?from=settings&device=active-line')
  await wrapper.get('.device-refresh').trigger('click')
  await flushPromises()
  expect(refreshDeviceWorkspace).toHaveBeenCalledTimes(1)
  expect(loadNetwork).toHaveBeenCalledWith(true, true)
  expect(loadDeviceConfiguration).toHaveBeenCalledWith('active-line', true)
  await wrapper.get('.section-back').trigger('click')
  await flushPromises()
  expect(router.currentRoute.value.query).toEqual({ from: 'settings' })
  await wrapper.get('.section-back').trigger('click')
  await flushPromises()
  expect(router.currentRoute.value.path).toBe('/settings')
})
