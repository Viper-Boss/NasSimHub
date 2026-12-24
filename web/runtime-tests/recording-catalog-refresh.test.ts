import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { createI18n } from 'vue-i18n'
import { gateway } from '../src/api/client'
import { ApiError, type CallRecordingSegment, type RecordingEntry } from '../src/api/types'
import RecordingsView from '../src/views/RecordingsView.vue'
import messages from '../src/i18n/locales/zh-CN'
import { sessionState } from '../src/state/session'
import { runtimeEventState } from '../src/state/runtimeEvents'
import { deleteRecording } from '../src/state/recordingDetail'
import {
  forgetCallRecordings, loadMoreRecordingEntries,
  recordingCatalogPagination, recordingCatalogState, refreshRecordingEntries, resetRecordingState
} from '../src/state/recording'

vi.mock('../src/api/client', () => ({
  fixtureMode: false, API_ROOT: '/test',
  gateway: { listCallRecordings: vi.fn(), listRecordings: vi.fn(), updateRecordings: vi.fn() }
}))
vi.mock('../src/state/session', async () => ({
  sessionState: (await import('vue')).reactive({
    status: 'authenticated', role: 'member', userID: 'one', allowedLineIDs: ['line']
  })
}))
vi.mock('../src/state/runtimeEvents', async () => ({
  runtimeEventState: (await import('vue')).reactive({ dataWatermark: 'one' })
}))
vi.mock('../src/state/workspace', () => ({
  loadBootstrap: vi.fn(), refreshContacts: vi.fn(), bootstrapResource: {},
  contactForNumber: vi.fn(), displayPhoneNumber: () => '', lineForKey: vi.fn(), lineKey: vi.fn()
}))

const at = '2026-01-01T00:00:00Z'
function entry(callID: string, id: string): RecordingEntry {
  return {
    id, call_id: callID, segment_index: 1, status: 'ready', recorded_at: at,
    duration_seconds: 15, size_bytes: 64000, playable: true, favorite: false,
    download_url: '/' + callID + '/' + id + '.ogg',
    call: {
      id: callID, line_id: 'line', remote_number: '', direction: 'incoming',
      started_at: at, duration_seconds: 15, missed: false, read: true, favorite: false
    }
  }
}
const first = entry('a', 'new')
const playing = entry('b', 'segment')
const page = (items: RecordingEntry[], cursor = '') => ({
  items, meta: { limit: 1, next_cursor: cursor, has_more: !!cursor }
})
const catalog = vi.mocked(gateway.listRecordings)
const segments = vi.mocked(gateway.listCallRecordings)

enableAutoUnmount(afterEach)
afterEach(resetRecordingState)
beforeEach(() => {
  vi.resetAllMocks()
  Object.assign(sessionState, { status: 'authenticated', userID: 'one', allowedLineIDs: ['line'] })
  catalog.mockImplementation(async query => query?.cursor ? page([playing], 'third') : page([first], 'second'))
  segments.mockResolvedValue([playing])
})

async function openPlayer(search = false) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: ['recordings', 'calls', 'communication/audio'].map(name => ({ name, path: '/' + name, component: RecordingsView }))
  })
  await router.push('/recordings')
  const wrapper = mount(RecordingsView, {
    global: {
      stubs: { ContactNumberActions: true, ContactHeaderIdentity: true, InfiniteScrollTrigger: true },
      plugins: [router, createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': messages } })]
    }
  })
  await flushPromises()
  if (search) {
    await wrapper.get('input[type=search]').setValue('line')
    await refreshRecordingEntries('line')
  }
  await loadMoreRecordingEntries()
  await nextTick()
  await wrapper.findAll('.recording-list-item')[1]!.trigger('click')
  await flushPromises()
  const audio = wrapper.get('audio').element
  audio.currentTime = 7
  await wrapper.get('.recording-tools button').trigger('click')
  const pause = vi.spyOn(audio, 'pause')
  return { wrapper, audio, pause, router }
}

it.each([true, false])('preserves the same player while renewing the cursor and verifying the segment (search %s)', async search => {
  const { wrapper, audio, pause } = await openPlayer(search)
  let release!: (rows: CallRecordingSegment[]) => void
  segments.mockImplementationOnce(() => new Promise(resolve => { release = resolve }))
  Object.assign(runtimeEventState, { dataWatermark: search ? 'filtered' : 'all' })
  await flushPromises()
  expect(segments).toHaveBeenCalledWith('b')
  expect(recordingCatalogState.data.map(item => item.id)).toEqual(['new'])
  expect(recordingCatalogPagination.nextCursor).toBe('second')
  expect(wrapper.get('audio').element).toBe(audio)
  release([{ ...playing }])
  await flushPromises()
  expect(catalog).toHaveBeenLastCalledWith(search ? { q: 'line' } : undefined)
  await loadMoreRecordingEntries()
  await nextTick()
  expect(wrapper.get('audio').element).toBe(audio)
  expect(audio.currentTime).toBe(7)
  expect(audio.playbackRate).toBe(1.25)
  expect(pause).not.toHaveBeenCalled()
})

it.each([401, 403, 404, 410])('drops the player and ignores an obsolete page after denial %i', async status => {
  const { wrapper, pause } = await openPlayer()
  let release!: (result: ReturnType<typeof page>) => void
  catalog.mockImplementationOnce(() => new Promise(resolve => { release = resolve }))
  const pending = loadMoreRecordingEntries()
  segments.mockRejectedValueOnce(new ApiError('removed', status))
  await refreshRecordingEntries()
  release(page([playing]))
  await pending
  await nextTick()
  expect(pause).toHaveBeenCalled()
  expect(wrapper.find('audio').exists()).toBe(false)
  expect(recordingCatalogState.detail).toBeNull()
  expect(catalog).toHaveBeenCalledTimes(4)
})

it('survives network and server failures and only accepts the exact call and segment', async () => {
  const { wrapper, audio } = await openPlayer()
  catalog.mockRejectedValueOnce(new Error('offline'))
  await refreshRecordingEntries()
  segments.mockRejectedValueOnce(new ApiError('busy', 503))
  await refreshRecordingEntries()
  expect(wrapper.get('audio').element).toBe(audio)
  segments.mockResolvedValueOnce([entry('a', 'segment'), entry('b', 'other')])
  await refreshRecordingEntries()
  expect(wrapper.find('audio').exists()).toBe(false)
})

it.each(['userID', 'status', 'allowedLineIDs'])('clears the player and discards late results on %s change', async field => {
  const { wrapper, pause } = await openPlayer()
  let release!: (rows: CallRecordingSegment[]) => void
  segments.mockImplementationOnce(() => new Promise(resolve => { release = resolve }))
  const pending = refreshRecordingEntries()
  await flushPromises()
  Object.assign(sessionState, { [field]: field === 'status' ? 'anonymous' : field === 'userID' ? 'two' : [] })
  await nextTick()
  expect(pause).toHaveBeenCalled()
  release([playing])
  await pending
  expect(wrapper.find('audio').exists()).toBe(false)
  expect(recordingCatalogState.data).toEqual([])
})

it.each(['catalog', 'cursor'])('forgets old recordings on forbidden %s', async path => {
  const { wrapper } = await openPlayer()
  catalog.mockRejectedValueOnce(new ApiError('denied', 403))
  await (path === 'cursor' ? loadMoreRecordingEntries() : refreshRecordingEntries())
  expect(wrapper.find('audio').exists()).toBe(false)
  expect(recordingCatalogState.status).toBe('forbidden')
  expect(recordingCatalogState.data).toEqual([])
})

it.each(['delete', 'forget', 'query', 'navigate', 'newer refresh'])('discards late detail responses after %s', async action => {
  const { wrapper, router } = await openPlayer()
  let release!: (rows: CallRecordingSegment[]) => void
  segments.mockImplementationOnce(() => new Promise(resolve => { release = resolve }))
  const pending = refreshRecordingEntries()
  await flushPromises()
  switch (action) {
    case 'delete':
      await deleteRecording('b', 'segment')
      expect(gateway.updateRecordings).toHaveBeenCalledWith('delete', [{ call_id: 'b', id: 'segment' }])
      break
    case 'forget': forgetCallRecordings('b'); break
    case 'query': await wrapper.get('input[type=search]').setValue('other'); break
    case 'navigate': await router.push('/recordings?selected=new&call=a'); break
    case 'newer refresh':
      catalog.mockResolvedValueOnce(page([first]))
      await refreshRecordingEntries()
      break
  }
  release([playing])
  await pending
  await nextTick()
  if (action === 'navigate') {
    expect(wrapper.get('audio').attributes('src')).toBe(first.download_url)
  } else {
    expect(wrapper.find('audio').exists()).toBe(false)
  }
})

it('prevents an older refresh from undoing a newer revocation', async () => {
  const { wrapper } = await openPlayer()
  let release!: (result: ReturnType<typeof page>) => void
  catalog.mockImplementationOnce(() => new Promise(resolve => { release = resolve }))
  const stale = refreshRecordingEntries()
  catalog.mockRejectedValueOnce(new ApiError('forbidden', 403))
  await refreshRecordingEntries()
  release(page([playing]))
  await stale
  expect(recordingCatalogState.status).toBe('forbidden')
  expect(wrapper.find('audio').exists()).toBe(false)
})

it('stops on a segment denial even if another page returned that segment during verification', async () => {
  const { wrapper } = await openPlayer()
  let deny!: (error: Error) => void
  segments.mockImplementationOnce(() => new Promise((_, reject) => { deny = reject }))
  const pending = refreshRecordingEntries()
  await flushPromises()
  await loadMoreRecordingEntries()
  await nextTick()
  deny(new ApiError('denied', 403))
  await pending
  expect(wrapper.find('audio').exists()).toBe(false)
  expect(recordingCatalogState.data.map(item => item.id)).toEqual(['new'])
})

it('preserves playback across invalid cursor recovery, then stops on a non-playable segment', async () => {
  const { wrapper, audio } = await openPlayer()
  catalog.mockRejectedValueOnce(new ApiError('expired', 400, 'invalid_argument', 'cursor'))
  await loadMoreRecordingEntries()
  expect(wrapper.get('audio').element).toBe(audio)
  segments.mockResolvedValueOnce([{ ...playing, status: 'failed', playable: false, download_url: undefined }])
  await refreshRecordingEntries()
  expect(wrapper.find('audio').exists()).toBe(false)
})

it('does not confuse the same segment id on another call when deleting or changing selection', async () => {
  const { wrapper, audio } = await openPlayer()
  const other = entry('c', playing.id)
  catalog.mockResolvedValueOnce(page([other], 'next'))
  await refreshRecordingEntries()
  expect(wrapper.get('audio').element).toBe(audio)
  await deleteRecording('c', playing.id)
  expect(wrapper.get('audio').element).toBe(audio)
  catalog.mockResolvedValueOnce(page([other], 'next'))
  await refreshRecordingEntries()
  await wrapper.get('.recording-list-item').trigger('click')
  await flushPromises()
  expect(wrapper.get('audio').element).not.toBe(audio)
  expect(wrapper.get('audio').attributes('src')).toBe(other.download_url)
})

it('never applies the previous account’s delete response to a newer catalog', async () => {
  await openPlayer()
  let release!: () => void
  vi.mocked(gateway.updateRecordings).mockImplementationOnce(() => new Promise<void>(resolve => { release = resolve }))
  const pending = deleteRecording(playing.call_id, playing.id)
  Object.assign(sessionState, { userID: 'two' })
  catalog.mockResolvedValueOnce(page([playing]))
  await refreshRecordingEntries()
  release()
  await pending
  expect(recordingCatalogState.data.map(item => item.id)).toEqual(['segment'])
  expect(recordingCatalogState.detail).toBeNull()
})
