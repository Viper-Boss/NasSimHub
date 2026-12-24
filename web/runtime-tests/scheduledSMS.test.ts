import { ApiError } from '../src/api/types'
import { mount, flushPromises } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { expect, it, vi } from 'vitest'
import { get, writeJSON } from '../src/api/client'
import SmsScheduleDialog from '../src/components/workspace/SmsScheduleDialog.vue'

vi.mock('../src/api/client', () => ({
  API_ROOT: '/api/v1', fixtureMode: false, get: vi.fn(), writeJSON: vi.fn()
}))
vi.mock('../src/state/workspace', () => ({ lineName: () => 'Line A' }))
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

it('reconciles a worker winning the cancellation race without retrying DELETE', async () => {
  vi.mocked(get).mockReset().mockResolvedValueOnce({ items: [{ ...task, state: 'pending' }] })
    .mockResolvedValueOnce({ items: [{ ...task, state: 'submitted' }] })
  vi.mocked(writeJSON).mockReset().mockRejectedValueOnce(new ApiError('started', 409, 'schedule_started'))
  const panel = dialog()
  await flushPromises()
  await panel.get('article button').trigger('click')
  await flushPromises()
  expect(panel.get('article b').text()).toBe('已提交')
  expect(panel.find('article button').exists()).toBe(false)
  expect(writeJSON).toHaveBeenCalledTimes(1)
  expect(panel.text()).not.toContain('已取消定时发送')
  panel.unmount()
})

it('recovers a failed list read and pauses automatic refresh on access denial', async () => {
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
  vi.mocked(get).mockReset().mockRejectedValueOnce(new Error('offline'))
    .mockResolvedValueOnce({ items: [{ ...task, state: 'pending' }] })
    .mockRejectedValueOnce(new ApiError('denied', 403))
  const panel = dialog()
  try {
    await flushPromises()
    expect(panel.find('[role=alert]').exists()).toBe(true)
    await vi.advanceTimersByTimeAsync(10000)
    expect(panel.find('article button').exists()).toBe(true)
    await vi.advanceTimersByTimeAsync(10000)
    expect(panel.find('article').exists()).toBe(false)
    await vi.advanceTimersByTimeAsync(30000)
    expect(get).toHaveBeenCalledTimes(3)
  } finally { panel.unmount(); vi.useRealTimers() }
})

it('bounds read recovery after a lost cancellation reply and reconciles manually', async () => {
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
  vi.mocked(get).mockReset().mockResolvedValueOnce({ items: [{ ...task, state: 'pending' }] })
    .mockRejectedValue(new Error('offline'))
  vi.mocked(writeJSON).mockReset().mockRejectedValueOnce(new Error('lost reply'))
  const panel = dialog()
  try {
    await flushPromises()
    await panel.get('article button').trigger('click')
    await flushPromises()
    expect(panel.get('article button').attributes('disabled')).toBeDefined()
    await vi.advanceTimersByTimeAsync(60000)
    expect(get).toHaveBeenCalledTimes(5)
    vi.mocked(get).mockResolvedValueOnce({ items: [{ ...task, state: 'canceled' }] })
    await panel.get('header button').trigger('click')
    await flushPromises()
    expect(panel.get('article b').text()).toBe('已取消')
    expect(panel.text()).not.toContain('无法确认取消结果')
    expect(writeJSON).toHaveBeenCalledTimes(1)
  } finally { panel.unmount(); vi.useRealTimers() }
})

it('drops cached SMS immediately when access is revoked during cancellation', async () => {
  vi.mocked(get).mockReset().mockResolvedValueOnce({ items: [{ ...task, state: 'pending' }] })
  vi.mocked(writeJSON).mockReset().mockRejectedValueOnce(new ApiError('denied', 403))
  const panel = dialog()
  await flushPromises()
  await panel.get('article button').trigger('click')
  await flushPromises()
  expect(panel.find('article').exists()).toBe(false)
  expect(panel.find('[role=alert]').exists()).toBe(true)
  expect(get).toHaveBeenCalledTimes(1)
  panel.unmount()
})
