import { afterEach, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import DeskHandoff from '../src/components/DeskHandoff.vue'
import { writeJSON } from '../src/api/client'
import { callState } from '../src/state/call'
import { syncCallMedia } from '../src/state/callMedia'
import { reconcileHandoff } from '../src/state/callHandoff'

vi.mock('../src/api/client', () => ({ writeJSON: vi.fn() }))
vi.mock('../src/state/call', () => ({
  callState: { session: null, busy: false }, requestActiveCallRefresh: vi.fn()
}))
vi.mock('../src/state/callMedia', () => ({
  callMediaState: { status: 'idle' }, syncCallMedia: vi.fn(), resumeCallAudio: vi.fn()
}))

afterEach(() => {
  reconcileHandoff(null)
  vi.clearAllMocks()
  vi.useRealTimers()
})

it('requests assistant takeover without exposing a code and waits for explicit acceptance', async () => {
  vi.useFakeTimers()
  const expires_at = new Date(Date.now() + 20_000).toISOString()
  vi.mocked(writeJSON).mockResolvedValue({ state: 'invited', ticket: 'assistant-ticket', expires_at })
  callState.session = {
    id: 'assistant', line_id: 'line1', direction: 'incoming', phase: 'active', control_state: 'occupied',
    remote_number: '', media_available: true, handoff_available: true, assistant_takeover: true,
    created_at: new Date().toISOString()
  }
  const panel = mount(DeskHandoff, {
    props: { session: callState.session, now: Date.now() },
    global: { plugins: [createI18n({ legacy: false, locale: 'zh-CN' })] }
  })
  expect(panel.get('button').text()).toBe('接管助理通话')
  await panel.get('button').trigger('click')
  await vi.advanceTimersByTimeAsync(0)
  expect(panel.html()).not.toContain('assistant-ticket')
  expect(panel.get('button').text()).toBe('在网页接听')
  expect(syncCallMedia).not.toHaveBeenCalled()
  await panel.get('button').trigger('click')
  expect(syncCallMedia).toHaveBeenCalledWith(callState.session, 'assistant-ticket')
  await panel.get('button.cancel').trigger('click')
  panel.unmount()
})

it('renders only the short code and requires a separate click after the desk phone authorizes', async () => {
  vi.useFakeTimers()
  const expires_at = new Date(Date.now() + 20_000).toISOString()
  vi.mocked(writeJSON)
    .mockResolvedValueOnce({ state: 'waiting', code: '345678', ticket: 'private-ticket', expires_at })
    .mockResolvedValue({ state: 'invited', expires_at })
  callState.session = {
    id: 'desk', line_id: 'line1', direction: 'outgoing', phase: 'active', control_state: 'occupied',
    remote_number: '', media_available: true, handoff_available: true, created_at: new Date().toISOString()
  }
  const panel = mount(DeskHandoff, {
    props: { session: callState.session, now: Date.now() },
    global: { plugins: [createI18n({ legacy: false, locale: 'zh-CN' })] }
  })
  expect(panel.get('button').text()).toBe('获取接力码')
  await panel.get('button').trigger('click')
  await vi.advanceTimersByTimeAsync(0)
  expect(panel.text()).toContain('**345678#')
  expect(panel.html()).not.toContain('private-ticket')
  expect(panel.text()).not.toContain('在网页接听')
  await vi.advanceTimersByTimeAsync(800)
  expect(panel.text()).not.toContain('345678')
  expect(panel.get('button').text()).toBe('在网页接听')
  expect(syncCallMedia).not.toHaveBeenCalled()
  await panel.get('button').trigger('click')
  expect(syncCallMedia).toHaveBeenCalledWith(callState.session, 'private-ticket')
  await panel.get('button.cancel').trigger('click')
  expect(panel.get('button').text()).toBe('获取接力码')
  expect(vi.mocked(writeJSON).mock.calls.at(-1)?.[2]).toEqual({ action: 'cancel', ticket: 'private-ticket' })
  panel.unmount()
})
