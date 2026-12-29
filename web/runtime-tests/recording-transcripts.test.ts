import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { defineComponent } from 'vue'
import { sessionState } from '../src/state/session'
import RecordingBrief from '../src/components/RecordingBrief.vue'
import { useRecordingTranscripts } from '../src/components/recordingTranscript'

vi.mock('../src/state/workspace', () => ({}))
const request = vi.hoisted(() => vi.fn())
vi.mock('../src/api/client', () => ({ fixtureMode: false, writeJSON: request }))
vi.mock('../src/state/session', async () => ({
  sessionState: (await import('vue')).reactive({
    userID: 'one', role: 'member', status: 'authenticated', allowedLineIDs: ['line']
  })
}))
const note = {
  line: 'line', call: 'call-1', at: 17, segment: 'seg', source: 'recording',
  summary: '送货', times: ['明天下午'], tasks: ['请回电'], transcript: '送货，请回电。'
}
const view = defineComponent({ setup: useRecordingTranscripts, template: '<div />' })
const result = { ready: true, lines: ['line'], jobs: null, notes: [note] }
enableAutoUnmount(afterEach)
beforeEach(() => {
  request.mockReset()
  sessionState.userID = 'one'
})
afterEach(() => vi.useRealTimers())

it('drops an outstanding list response when the account changes', async () => {
  let finish!: (value: unknown) => void
  request.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    .mockResolvedValueOnce({ ...result, notes: null })
  const wrapper = mount(view)
  sessionState.userID = 'other'
  finish(result)
  await flushPromises()
  expect(request.mock.calls[0]![4].aborted).toBe(true)
  expect(wrapper.vm.notes).toEqual([])
})

it('polls active stages only, retries locally, and never posts transcript text', async () => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  const job = { call: 'call-1', segment: 'seg', line: 'line', stage: 'recognizing' }
  request.mockResolvedValueOnce({ ...result, notes: [], jobs: [job] })
    .mockResolvedValueOnce({ ...result, notes: [], jobs: [{ ...job, stage: 'failed' }] })
    .mockResolvedValueOnce({}).mockResolvedValueOnce(result)
  const wrapper = mount(view)
  await flushPromises()
  expect(wrapper.vm.jobs[0]?.stage).toBe('recognizing')
  await vi.advanceTimersByTimeAsync(5000)
  expect(wrapper.vm.jobs[0]?.stage).toBe('failed')
  expect(request).toHaveBeenCalledTimes(2)
  await wrapper.vm.change('queue', 'call-1', 'seg')
  expect(request.mock.calls[2]![2]).toEqual({ action: 'queue', local_only: true, call: 'call-1', segment: 'seg' })
  expect(wrapper.vm.notes).toEqual([note])
  expect(wrapper.vm.jobs).toEqual([])
})

it('requires review of the current source before opening a call reminder', async () => {
  const wrapper = mount(RecordingBrief, {
    props: { note, contact: '陈女士' },
    global: {
      stubs: { AiTranslation: true, SourceReminder: true },
      plugins: [createI18n({ legacy: false, locale: 'zh-CN' })]
    }
  })
  expect(wrapper.text()).toContain(note.transcript)
  expect(wrapper.text()).toContain('陈女士')
  expect(wrapper.text()).toContain('明天下午')
  expect(wrapper.get('button').element.disabled).toBe(true)
  expect(wrapper.getComponent({ name: 'AiTranslation' }).props()).toMatchObject({ text: note.transcript, kind: 'call', lineId: 'line' })
  await wrapper.get('input').setValue(true)
  await wrapper.get('button').trigger('click')
  expect(wrapper.getComponent({ name: 'SourceReminder' }).props()).toMatchObject({ sourceId: note.call, kind: 'call' })
  await wrapper.setProps({ note: { ...note, segment: 'different' } })
  expect(wrapper.get('button').element.disabled).toBe(true)
  expect(wrapper.findComponent({ name: 'SourceReminder' }).exists()).toBe(false)
})
