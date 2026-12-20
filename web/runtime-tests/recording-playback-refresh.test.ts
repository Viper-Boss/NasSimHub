import { afterEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import { createI18n } from 'vue-i18n'
import { gateway } from '../src/api/client'
import { ApiError, type CallRecordingSegment } from '../src/api/types'
import RecordingList from '../src/components/RecordingList.vue'
import messages from '../src/i18n/locales/zh-CN'
import { refreshRecordingWorkspace, resetRecordingState } from '../src/state/recording'

vi.mock('../src/api/client', () => ({
  fixtureMode: false,
  gateway: { listCallRecordings: vi.fn(), listRecordings: vi.fn() }
}))

enableAutoUnmount(afterEach)
afterEach(resetRecordingState)

it('keeps the playing audio mounted during a same-call refresh and clears it on removal or access loss', async () => {
  const segment: CallRecordingSegment = {
    id: 'recording-1',
    call_id: 'call-1',
    segment_index: 1,
    status: 'ready',
    recorded_at: '2026-01-01T00:00:00Z',
    duration_seconds: 15,
    size_bytes: 61_394,
    playable: true,
    content_type: 'audio/ogg',
    download_url: '/test-recording.ogg'
  }
  const list = vi.mocked(gateway.listCallRecordings)
  list.mockResolvedValue([segment])
  const wrapper = mount(RecordingList, {
    props: { callId: segment.call_id },
    global: {
      plugins: [createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': messages } })]
    }
  })
  await flushPromises()
  const player = wrapper.get('audio').element
  const pause = vi.spyOn(player, 'pause')
  player.currentTime = 7
  let complete!: (segments: CallRecordingSegment[]) => void
  list.mockImplementationOnce(() => new Promise(resolve => { complete = resolve }))
  const refreshing = refreshRecordingWorkspace(false)
  await nextTick()
  expect(wrapper.get('audio').element).toBe(player)
  expect(player.currentTime).toBe(7)
  complete([{ ...segment }])
  await refreshing
  await nextTick()
  expect(wrapper.get('audio').element).toBe(player)
  expect(pause).not.toHaveBeenCalled()

  list.mockRejectedValueOnce(new Error('connection interrupted'))
  await refreshRecordingWorkspace(false)
  expect(wrapper.get('audio').element).toBe(player)

  list.mockResolvedValueOnce([])
  await refreshRecordingWorkspace(false)
  expect(wrapper.find('audio').exists()).toBe(false)
  list.mockResolvedValueOnce([segment])
  await refreshRecordingWorkspace(false)
  expect(wrapper.find('audio').exists()).toBe(true)
  list.mockRejectedValueOnce(new ApiError('Forbidden', 403, 'forbidden'))
  await refreshRecordingWorkspace(false)
  expect(wrapper.find('audio').exists()).toBe(false)
})
