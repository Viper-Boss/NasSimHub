import { expect, it, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import AutoUpdateCard from '../src/components/AutoUpdateCard.vue'

const send = vi.hoisted(() => vi.fn())
vi.mock('../src/api/client', () => ({fixtureMode: false, writeJSON: send}))
vi.mock('../src/components/FleetVersions.vue', () => ({default: {template:'<div />'}}))

it('selects stable downloads, preserves sharing, and turns off only NAS installs', async () => {
  let settings = {auto: false, p2p: true, channel: 'beta', install_hub: false}
  send.mockImplementation(async (_url, _method, input) => {
    if (input.action === 'settings') settings = input.settings
    return { settings, items: [], checked:'2026', native:true, cached_worker:true,
      automatic:{supported:true, phase:'watching', previous:['v1.227.0','v1.226.0']} }
  })
  const wrapper = mount(AutoUpdateCard, { global: {plugins:[createI18n({legacy:false,locale:'zh-CN'})]} })
  await flushPromises()
  const toggle = wrapper.get('.gateway-auto input')
  await toggle.setValue(true)
  await flushPromises()
  expect(settings).toEqual({auto:true, p2p:true, channel:'stable', install_hub:true})
  expect(wrapper.text()).toContain('v1.227.0 / v1.226.0')
  expect(wrapper.text()).toContain('后台监测中')
  await toggle.setValue(false)
  await flushPromises()
  expect(settings).toEqual({auto:true, p2p:true, channel:'stable', install_hub:false})
  wrapper.unmount()
})
