import { computed, onScopeDispose, ref, shallowRef, watch } from 'vue'
import { fixtureMode, writeJSON } from '../api/client'
import type { HubNote } from '../api/hubOps'
import { sessionState } from '../state/session'

export type RecordingNote = HubNote & { line: string; times?: string[] }
export type RecordingJob = {
  call: string; segment: string; line: string; at: number
  stage: 'queued' | 'reading' | 'recognizing' | 'saving' | 'failed'
}
type Board = { ready: boolean; lines: string[] | null; jobs: RecordingJob[] | null; notes: RecordingNote[] | null }
const endpoint = '/api/v1/recordings/transcripts'
export const voiceCopy = (locale: string) => locale.startsWith('zh') ? {
  queued: '排队中', reading: '读取录音', recognizing: '本机识别中', saving: '保存中', failed: '转写失败',
  queue: '转写队列', grant: '请先在 AI 助理中授权当前线路', remove: '删除转写', cancel: '取消任务',
  deleteQuestion: '取消本段任务并删除当前账号的转写与摘要？原录音和已设置的提醒会保留。',
  privacy: '本段录音仅由 NAS 本机识别。每个账号加密保留最近 30 段，每段最多 12000 字，撤销线路授权时清除。重启后未完成任务需要重新提交。',
  purpose: '来意摘录', contact: '通话对象', time: '提到的时间', unknown: '未识别', original: '转写原文',
  review: '已核对原文及通话对象', remind: '将这通电话加入待办', reminder: '提醒关联原通话，请自行选择日期和时间。每通电话只保留一条提醒。',
  untimed: '本段没有可用的分段时间戳。', busy: '队列已满，请稍后重试。'
} : {
  queued: 'Queued', reading: 'Reading audio', recognizing: 'Recognizing locally', saving: 'Saving', failed: 'Failed',
  queue: 'Transcription queue', grant: 'Authorize this line in AI assistant first', remove: 'Delete transcript', cancel: 'Cancel task',
  deleteQuestion: 'Cancel this job and erase its transcript and summary for your account? Audio and reminders will be kept.',
  privacy: 'Audio stays on this NAS. The latest 30 segments per account are encrypted, up to 12,000 characters each. Revoking a line erases its transcripts. Restart interrupted jobs manually.',
  purpose: 'Purpose excerpt', contact: 'Other party', time: 'Times mentioned', unknown: 'Not identified', original: 'Original transcript',
  review: 'I checked the transcript and the other party', remind: 'Add this call to follow-ups', reminder: 'Choose a date and time for the original call. Each call can have one reminder.',
  untimed: 'No usable segment timestamps for this clip.', busy: 'Queue full. Try again later.'
}

export function useRecordingTranscripts() {
  const board = shallowRef<Board>()
  const noteFailed = ref(false)
  const pending = ref(false)
  const failure = ref<'failed' | 'busy' | ''>('')
  const notes = computed(() => board.value?.notes ?? [])
  const jobs = computed(() => board.value?.jobs ?? [])
  const scope = computed(() => !fixtureMode && sessionState.status === 'authenticated' && sessionState.userID
    ? JSON.stringify([sessionState.userID, sessionState.role, sessionState.allowedLineIDs]) : '')
  let timer: number | undefined
  let controller = new AbortController()
  let revision = 0

  function reset() {
    controller.abort()
    window.clearTimeout(timer)
    board.value = undefined
    noteFailed.value = pending.value = false
    failure.value = ''
    revision++
  }
  async function refreshNotes() {
    if (!scope.value || controller.signal.aborted) return
    window.clearTimeout(timer)
    const current = ++revision
    try {
      const result = await writeJSON(endpoint, 'POST', { action: 'list' }, 200, controller.signal) as Board
      if (revision !== current) return
      board.value = result
      noteFailed.value = false
      if (jobs.value.some(j => j.stage !== 'failed')) timer = window.setTimeout(refreshNotes, 1600)
    } catch {
      if (revision !== current) return
      board.value = undefined
      noteFailed.value = true
    }
  }
  async function change(action: 'queue' | 'delete', call: string, segment: string) {
    if (!scope.value || pending.value || controller.signal.aborted) return
    const { signal } = controller
    pending.value = true
    failure.value = ''
    try {
      await writeJSON(endpoint, 'POST', { action, call, segment, local_only: true }, 200, signal)
    } catch (err) {
      if (!signal.aborted) failure.value = (err as { status?: number })?.status === 429 ? 'busy' : 'failed'
    } finally {
      if (!signal.aborted) {
        await refreshNotes()
        if (!signal.aborted) pending.value = false
      }
    }
  }
  watch(scope, () => {
    reset()
    controller = new AbortController()
    void refreshNotes()
  }, { immediate: true, flush: 'sync' })
  onScopeDispose(reset)
  return { board, notes, jobs, noteFailed, refreshNotes, scope, pending, failure, change }
}
