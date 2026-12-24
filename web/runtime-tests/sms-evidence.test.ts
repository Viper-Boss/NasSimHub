import { test, vi, expect } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { reactive } from 'vue'
import type { Message } from '../src/api/types'
import SmsEvidence from '../src/views/messages/SmsEvidence.vue'

const { get } = vi.hoisted(() => ({ get: vi.fn() }))
vi.mock('../src/api/client', () => ({ API_ROOT: '/api/v1', get }))
vi.mock('../src/state/session', async () => {
  const { reactive } = await import('vue')
  return { sessionState: reactive({ userID:'viewer', role:'admin', status:'authenticated', allowedLineIDs:['one'] }) }
})
import { sessionState } from '../src/state/session'

test('status reads only on demand and never paints a previous line or authorization', async () => {
  const message = reactive({ id:'42', line_id:'one', direction:'incoming', peer:'service' } as Message)
  const wrapper = mount(SmsEvidence, { props: { message }, global: { plugins: [createI18n({ legacy:false, locale:'en-US' })] } })
  expect(get).not.toHaveBeenCalled()
  let finish!: (data: unknown) => void
  get.mockImplementation(() => new Promise(resolve => { finish = resolve }))
  await wrapper.get('button').trigger('click')
  expect(get).toHaveBeenCalledWith('/api/v1/messages?line_id=one&peer=service&evidence_id=42')
  message.line_id = 'two'
  finish({ id:'42', direction:'incoming', read:true })
  await flushPromises()
  expect(wrapper.get('button').attributes('aria-expanded')).toBe('false')
  expect(wrapper.text()).not.toContain('Read')
  message.line_id = 'one'
  await wrapper.get('button').trigger('click')
  Object.assign(sessionState, { role:'member' })
  finish({ id:'42', direction:'incoming', read:true, dispatches:[{ state:'sent', attempts:1, backup:false }] })
  await flushPromises()
  expect(wrapper.text()).not.toContain('Sent')
  expect(wrapper.get('button').attributes('aria-expanded')).toBe('false')
  wrapper.unmount()
})
