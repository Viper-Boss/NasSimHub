import { mount, flushPromises } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { expect, it, vi } from 'vitest'
import { get, writeJSON } from '../src/api/client'
import SmsScheduleDialog from '../src/components/workspace/SmsScheduleDialog.vue'

vi.mock('../src/api/client', () => ({
  API_ROOT: '/api/v1', fixtureMode: false, get: vi.fn(), writeJSON: vi.fn()
}))
vi.mock('../src/state/workspace', () => ({ lineForKey: () => ({ line_label: 'Line A' }) }))
vi.mock('../src/state/confirmation', () => ({ requestConfirmation: vi.fn(async () => true) }))

const draft = { to: '+12025550123', line_id: 'test-sim', content: 'local mock' }
const task = { ...draft, id: 'mock', state: 'pending', send_at: new Date(Date.now() + 120000).toISOString() }
function dialog(message?: typeof draft) {
  return mount(SmsScheduleDialog, {
    props: { message },
    global: {
      plugins: [createI18n({ legacy: false, locale: 'zh-CN' })],
      stubs: { OverlayDialog: { template: '<div><slot /></div>' } }
    }
  })
}

it('uses the same idempotency key after an uncertain response and leaves the draft until confirmed', async () => {
  vi.mocked(writeJSON).mockReset().mockRejectedValueOnce(new Error('network')).mockResolvedValueOnce(task)
  vi.mocked(get).mockResolvedValue({ items: [task] })
  const panel = dialog(draft)
  await panel.get('.primary-button').trigger('click')
  await flushPromises()
  expect(panel.emitted('booked')).toBeUndefined()
  expect(panel.get('[role=alert]').text()).toContain('避免重复发送')
  await panel.get('.primary-button').trigger('click')
  await flushPromises()
  const calls = vi.mocked(writeJSON).mock.calls
  expect(calls[0]?.[2]).toEqual(calls[1]?.[2])
  expect(calls[0]).toEqual(['/api/v1/messages/scheduled', 'POST', expect.objectContaining({
    ...draft, request_id: expect.stringMatching(/^[a-f0-9]{32}$/), send_at: expect.stringMatching(/Z$/)
  }), 201])
  expect(panel.emitted('booked')).toHaveLength(1)
  panel.unmount()
})

it('only offers cancellation for pending messages and never calls the direct send endpoint', async () => {
  vi.mocked(writeJSON).mockReset().mockResolvedValue(undefined)
  vi.mocked(get).mockResolvedValue({ items: [task, { ...task, id: 'other', state: 'uncertain' }] })
  const panel = dialog()
  await flushPromises()
  expect(panel.findAll('article button')).toHaveLength(1)
  expect(panel.text()).toContain('结果待核实')
  await panel.get('article button').trigger('click')
  await flushPromises()
  expect(writeJSON).toHaveBeenCalledExactlyOnceWith('/api/v1/messages/scheduled', 'DELETE', { id: 'mock' }, 204)
  expect(panel.text()).toContain('已取消')
  panel.unmount()
})
