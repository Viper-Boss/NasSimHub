import { mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import { createI18n } from 'vue-i18n'
import { afterEach, expect, test, vi } from 'vitest'
import SensitiveValue from '../src/components/SensitiveValue.vue'
import { maskIdentifier } from '../src/utils/privacy'

afterEach(() => {
  vi.useRealTimers()
})

test('short identifiers never leak in the default display', () => {
  expect(maskIdentifier()).toBe('—')
  expect(maskIdentifier('  ')).toBe('—')
  for (const value of ['1', '000000', ' 00000000 ', '😀😀😀😀😀']) {
    expect(maskIdentifier(value)).toBe('••••')
  }
  expect(maskIdentifier(' 000001234 ')).toBe('••••1234')
})

test('short values can be revealed, and re-mask on timeout and line changes', async () => {
  vi.useFakeTimers()
  const i18n = createI18n({
    legacy: false,
    locale: 'en',
    messages: { en: { diagnostics: { showIdentifier: 'Show {label}', hideIdentifier: 'Hide {label}' } } }
  })
  const wrapper = mount(SensitiveValue, {
    props: { value: '00000000', label: 'SIM' },
    global: { plugins: [i18n] }
  })
  try {
    expect(wrapper.html()).not.toContain('00000000')
    await wrapper.get('button').trigger('click')
    expect(wrapper.get('code').text()).toBe('00000000')
    vi.advanceTimersByTime(30_000)
    await nextTick()
    expect(wrapper.get('code').text()).toBe('••••')
    await wrapper.get('button').trigger('click')
    await wrapper.setProps({ value: '00001111' })
    expect(wrapper.get('button').attributes('aria-pressed')).toBe('false')
    expect(wrapper.html()).not.toContain('00001111')
    await wrapper.setProps({ value: ' ' })
    expect(wrapper.find('button').exists()).toBe(false)
    expect(wrapper.get('code').text()).toBe('—')
  } finally {
    wrapper.unmount()
  }
})
