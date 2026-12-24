import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, shallowMount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { nextTick, reactive } from 'vue'
import CallsView from '../src/views/CallsView.vue'
import messages from '../src/i18n/locales/zh-CN'
import { callsResource, markMissedCallRead } from '../src/state/workspace'

const route = reactive({ name: 'calls', query: { selected: '' } })
vi.mock('vue-router', async importOriginal => ({
  ...await importOriginal<typeof import('vue-router')>(),
  useRoute: () => route,
  useRouter: () => ({
    push: async ({query}: {query: {selected: string}}) => {
      route.query = query
      await nextTick()
    }
  })
}))
vi.mock('../src/state/workspace', async importOriginal => ({
  ...await importOriginal<typeof import('../src/state/workspace')>(),
  markMissedCallRead: vi.fn(),
  refreshCalls: vi.fn(),
  refreshContacts: vi.fn(),
  loadBootstrap: vi.fn()
}))
vi.mock('../src/state/recording', async importOriginal => ({
  ...await importOriginal<typeof import('../src/state/recording')>(),
  refreshRecordingWorkspace: vi.fn()
}))

const show = () => shallowMount(CallsView, {
  global: {
    plugins: [createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': messages } })],
    stubs: {
      WorkspaceMasterDetail: {template: '<div><slot name="list" /></div>'},
      RouterLink: true
    }
  }
})

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.spyOn(document, 'hasFocus').mockReturnValue(true)
  vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
  route.query.selected = ''
  callsResource.status = 'ready'
  callsResource.data = ['first','second'].map(id => ({
    id, line_id: 'line-' + id, direction: 'incoming', remote_number: '',
    started_at: '2026-01-01T00:00:00Z', duration_seconds: 0, missed: true, read: false, favorite: false
  }))
  vi.mocked(markMissedCallRead).mockReset()
})

it('sends a single acknowledgement through selection, focus and a refreshed snapshot', async () => {
  const pending = Promise.withResolvers<void>()
  vi.mocked(markMissedCallRead).mockReturnValue(pending.promise)
  const view = show()
  await view.get('.missed-reminder').trigger('click')
  await flushPromises()
  window.dispatchEvent(new Event('focus'))
  document.dispatchEvent(new Event('visibilitychange'))
  callsResource.data = callsResource.data.map(c => ({...c}))
  await nextTick()
  expect(markMissedCallRead).toHaveBeenCalledTimes(1)
  expect(markMissedCallRead).toHaveBeenCalledWith(expect.objectContaining({id:'first'}))
  pending.resolve()
})

it('keeps independent missed calls separate and ignores stale errors', async () => {
  const pending = Promise.withResolvers<void>()
  vi.mocked(markMissedCallRead).mockReturnValueOnce(pending.promise).mockResolvedValue(undefined)
  route.query.selected = 'first'
  const view = show()
  route.query.selected = 'second'
  await flushPromises()
  expect(vi.mocked(markMissedCallRead).mock.calls.map(([call])=>call.id)).toEqual(['first','second'])
  pending.reject(new Error('old failure'))
  await flushPromises()
  expect(view.text()).not.toContain('old failure')
})

it('only acknowledges focused, visible missed calls and allows a retry after failure', async () => {
  vi.mocked(document.hasFocus).mockReturnValue(false)
  vi.mocked(markMissedCallRead).mockRejectedValueOnce(new Error('try again')).mockResolvedValue(undefined)
  route.query.selected = 'first'
  const view = show()
  await flushPromises()
  expect(markMissedCallRead).not.toHaveBeenCalled()
  vi.mocked(document.hasFocus).mockReturnValue(true)
  window.dispatchEvent(new Event('focus'))
  await flushPromises()
  expect(view.text()).toContain('try again')
  window.dispatchEvent(new Event('focus'))
  await flushPromises()
  expect(markMissedCallRead).toHaveBeenCalledTimes(2)
  expect(view.text()).not.toContain('try again')
})

it('retries by reopening the same row, but leaves previously resolved calls alone', async () => {
  callsResource.data[1]!.read = true
  vi.mocked(markMissedCallRead).mockRejectedValue(new Error('unacknowledged'))
  route.query.selected = 'first'
  const view = show()
  await flushPromises()
  expect(view.text()).toContain('unacknowledged')
  await view.get('.missed-reminder').trigger('click')
  await flushPromises()
  expect(markMissedCallRead).toHaveBeenCalledTimes(2)
  route.query.selected = 'second'
  await flushPromises()
  expect(markMissedCallRead).toHaveBeenCalledTimes(2)
  expect(view.text()).not.toContain('unacknowledged')
})
