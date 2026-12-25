import { expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { i18n } from '../src/i18n'
import NasPreflightPanel from '../src/components/NasPreflightPanel.vue'

it('carries its own labels, falling back to English', async () => {
  const panel = mount(NasPreflightPanel, { global: { plugins: [i18n] } })
  const title = () => panel.get('#nas-preflight-title').text()
  expect(title()).toBe('fnOS deployment checks')
  i18n.global.locale.value = 'ja-JP'
  await panel.vm.$nextTick()
  expect(title()).toBe('fnOS deployment checks')
  i18n.global.locale.value = 'zh-CN'
  await panel.vm.$nextTick()
  expect(title()).toContain('飞牛')
  expect(panel.html()).not.toContain('nasPreflight.')
  panel.unmount()
})
