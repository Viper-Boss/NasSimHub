<script setup lang="ts">
import { useCommunicationLabels } from '../components/workspace/communicationLabels'
import { homeTime } from '../components/workspace/communicationTime'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { AudioLines, Download, Phone, Star, Trash2 } from '@lucide/vue'
import type { RecordingEntry } from '../api/types'
import { sessionState } from '../state/session'
import { useRecordingTranscripts, voiceCopy } from '../components/recordingTranscript'
import RecordingBrief from '../components/RecordingBrief.vue'
import { recordingText } from '../i18n/recordingCenter'
import { matchingNotes, monthQuery } from '../utils/recordingCenter'
import BatchActionBar from '../components/BatchActionBar.vue'
import CommunicationAvatar from '../components/CommunicationAvatar.vue'
import ContactHeaderIdentity from '../components/ContactHeaderIdentity.vue'
import ContactNumberActions from '../components/ContactNumberActions.vue'
import FavoriteFilterButton from '../components/FavoriteFilterButton.vue'
import InfiniteScrollTrigger from '../components/InfiniteScrollTrigger.vue'
import LineSelector from '../components/LineSelector.vue'
import LineTag from '../components/LineTag.vue'
import ListItemAvatarStatus from '../components/ListItemAvatarStatus.vue'
import ListItemStatusRail from '../components/ListItemStatusRail.vue'
import ListSkeleton from '../components/ListSkeleton.vue'
import ListSelectionToggle from '../components/ListSelectionToggle.vue'
import RecordingAudit from '../components/RecordingAudit.vue'
import RecordingPlayer from '../components/RecordingPlayer.vue'
import SearchField from '../components/SearchField.vue'
import SelectableListRow from '../components/SelectableListRow.vue'
import StatePanel from '../components/StatePanel.vue'
import SwipeActionRow from '../components/SwipeActionRow.vue'
import LoadingSkeletonBoundary from '../components/skeletons/LoadingSkeletonBoundary.vue'
import WorkspaceDetailSkeleton from '../components/skeletons/WorkspaceDetailSkeleton.vue'
import CommunicationStart from '../components/workspace/CommunicationStart.vue'
import CommunicationListToolbar from '../components/workspace/CommunicationListToolbar.vue'
import FavoriteActionButton from '../components/workspace/FavoriteActionButton.vue'
import WorkspaceDetailActions from '../components/workspace/WorkspaceDetailActions.vue'
import WorkspaceDetailHeader from '../components/workspace/WorkspaceDetailHeader.vue'
import WorkspaceDetailPane from '../components/workspace/WorkspaceDetailPane.vue'
import WorkspaceListHeader from '../components/workspace/WorkspaceListHeader.vue'
import WorkspaceMasterDetail from '../components/workspace/WorkspaceMasterDetail.vue'
import { useInitialLoadBarrier } from '../composables/useInitialLoadBarrier'
import { useDurablePageRefresh } from '../composables/useDurablePageRefresh'
import { useListArrivals } from '../composables/useListArrivals'
import { useListSelection } from '../composables/useListSelection'
import { skeletonPreviewEnabled } from '../composables/useSkeletonPreview'
import { requestConfirmation } from '../state/confirmation'
import { openDialerAndCall } from '../state/ui'
import {
  clearRecordingCatalog,
  loadRecordingEntries,
  loadMoreRecordingEntries,
  recordingCatalogPagination,
  recordingCatalogState,
  recordingKey,
  refreshRecordingEntries,
  setRecordingDetailVerifier
} from '../state/recording'
import { deleteRecording, deleteRecordings, reconcileDetail, protectRecording, setRecordingsFavorite } from '../state/recordingDetail'
import {
  bootstrapResource,
  capabilityReason,
  contactForNumber,
  displayPhoneNumber,
  lineForKey,
  lineKey,
  loadBootstrap,
  refreshContacts
} from '../state/workspace'
import { formatDateTime, formatDuration, formatRelativeDate } from '../utils/format'
import { isContactPhoneCandidate } from '../utils/communicationAddress'
import { lineTagFallback, lineTagLine } from '../utils/lineIdentity'

const route = useRoute()
const router = useRouter()
const copy = useCommunicationLabels()
const { t,locale } = useI18n()
const words=computed(()=>recordingText(locale.value))
const month=ref('')
const titleQuery=ref('')
const search=computed(()=>monthQuery(month.value,titleQuery.value))
const noteTerm=ref('')
const { board, jobs, notes, noteFailed, refreshNotes, scope, pending, failure, change } = useRecordingTranscripts()
const voice = computed(() => voiceCopy(locale.value))
const allowed=computed(()=>sessionState.status==='authenticated' && sessionState.role==='admin')
const matching=computed(()=>matchingNotes(notes.value,noteTerm.value))
let ownerGeneration=0
const lineFilterKey = ref('all')
const favoriteOnly = ref(route.query.favorite === '1')
const deletingRecordingID = ref('')
const favoritePendingCallID = ref('')
const deleteError = ref('')
const batchBusy = ref(false)
const selection = useListSelection<RecordingEntry>(recordingKey)
const selecting = selection.active
const selectionCount = selection.count
const { loading: initialLoading, waitFor: waitForInitialLoad } = useInitialLoadBarrier()
useDurablePageRefresh(
  () => Promise.all([
    refreshRecordingEntries(search.value),
    refreshContacts()
  ]),
  { enabled: () => route.name === 'recordings' && sessionState.status === 'authenticated' }
)
const recordingArrivals = useListArrivals(
  () => ({
    items: recordingCatalogState.data,
    ready: recordingCatalogState.status === 'ready',
    animate: !recordingCatalogPagination.loadingMore
  }),
  recordingKey
)
let searchTimer: number | undefined

watch(() => JSON.stringify([
  sessionState.status, sessionState.role, sessionState.userID, [...sessionState.allowedLineIDs].sort()
]), (_, previous) => {
  if (previous !== undefined) {
    deleteError.value = ''
    if (searchTimer !== undefined) window.clearTimeout(searchTimer)
    selection.exit()
    clearRecordingCatalog()
  }
  ownerGeneration++
  noteTerm.value=''
},{immediate:true,flush:'sync'})

const selectedID = computed(() =>
  typeof route.query.selected === 'string' ? route.query.selected : ''
)
const selectedCallID = computed(() =>
  typeof route.query.call === 'string' ? route.query.call : ''
)
const selected = computed(() => recordingCatalogState.detail)

function canOpen(entry: RecordingEntry): boolean {
  return sessionState.status === 'authenticated' && entry.call.id === entry.call_id &&
    (sessionState.role === 'admin' || sessionState.allowedLineIDs.includes(entry.call.line_id))
}

function isSelected(entry: RecordingEntry): boolean {
  return !!selected.value && recordingKey(selected.value) === recordingKey(entry)
}

// Resolve legacy links once, then keep the exact call/segment identity. Once
// revoked or removed, do not page through older results to reopen the same URL.
const resolved = ref(false)
watch([selectedID, selectedCallID, search], () => {
  resolved.value = false
  recordingCatalogState.detail = null
}, { immediate: true, flush: 'sync' })
watch(
  [selectedID, selectedCallID, search, () => recordingCatalogState.data,
    () => recordingCatalogState.status, () => recordingCatalogPagination.hasMore,
    () => recordingCatalogPagination.loadingMore],
  ([id, callID, query, entries, status, hasMore, loadingMore]) => {
    if (!id || status !== 'ready' || query.trim() !== recordingCatalogState.query ||
        sessionState.status !== 'authenticated' || (resolved.value && !selected.value)) return
    const owner = selected.value?.call_id || callID
    const entry = entries.find(item => item.id === id && (!owner || item.call_id === owner))
    if (!entry) {
      if (!resolved.value && hasMore && !loadingMore && !recordingCatalogPagination.error && !query.trim()) {
        void loadMoreRecordingEntries()
      }
      return
    }
    if (!canOpen(entry)) {
      recordingCatalogState.detail = null
      return
    }
    resolved.value = true
    recordingCatalogState.detail = entry
  },
  { immediate: true }
)
function matchesSelected(item: { call: string; segment?: string; line: string }) {
  return item.call === selected.value?.call_id && item.segment === selected.value?.id && item.line === selected.value?.call.line_id
}
const transcript = computed(() => notes.value.find(matchesSelected))
const task = computed(() => jobs.value.find(matchesSelected))
const processing = computed(() => task.value && task.value.stage !== 'failed')
const permitted = computed(() => board.value?.lines?.includes(selected.value?.call.line_id ?? ''))
watch(selected, () => { failure.value = '' })
async function changeTranscript(record: RecordingEntry, action: 'queue' | 'delete') {
  if (pending.value) return
  const generation = ownerGeneration
  const title = action === 'queue' ? words.value.transcribe : processing.value ? voice.value.cancel : voice.value.remove
  const message = action === 'queue' ? words.value.confirm + ' ' + voice.value.privacy : voice.value.deleteQuestion
  if (!await requestConfirmation({title, message, confirmLabel: title})) return
  if (generation === ownerGeneration && isSelected(record)) await change(action, record.call.id, record.id)
}
function openTranscript(n: { call: string; segment?: string }){
  if(!n.segment)return
  month.value=''
  titleQuery.value=n.segment
  favoriteOnly.value=false
  lineFilterKey.value='all'
  noteTerm.value=''
  void router.push({name:'recordings',query:{selected:n.segment,call:n.call}})
}
const lines = computed(() => bootstrapResource.data?.lines || [])
const defaultLineID = computed(
  () => bootstrapResource.data?.line_settings.default_line_id || ''
)
const selectedContact = computed(() =>
  selected.value ? contactForNumber(selected.value.call.remote_number) : undefined
)
const filteredRecordings = computed(() => {
  return recordingCatalogState.data.filter(recording => {
    if (favoriteOnly.value && !recording.favorite) return false
    if (lineFilterKey.value === 'all') return true
    const line = lineForRecording(recording)
    return line ? lineKey(line) === lineFilterKey.value : false
  })
})
const batchRecordings = computed(() => selection.selected(filteredRecordings.value))
const batchAllFavorite = computed(
  () =>
    batchRecordings.value.length > 0 &&
    batchRecordings.value.every(recording => recording.favorite)
)

function displayName(recording: RecordingEntry): string {
  return (
    contactForNumber(recording.call.remote_number)?.display_name ||
    recording.call.display_name ||
    recordingDisplayNumber(recording) ||
    // A withheld caller ID has no number to show, and a row with no label at
    // all reads as a rendering fault rather than as an anonymous call.
    t('calls.unknownNumber')
  )
}

function recordingDisplayNumber(recording: RecordingEntry): string {
  return displayPhoneNumber(
    recording.call.remote_number,
    recording.call.line_id
  )
}

const dialUnavailable = computed(() => capabilityReason('dial'))

function callBack(recording: RecordingEntry): void {
  const call = recording.call
  if (dialUnavailable.value || !isContactPhoneCandidate(call.remote_number)) return
  openDialerAndCall(call.remote_number, displayName(recording), call.line_id.trim())
}

function avatar(recording: RecordingEntry): string {
  return contactForNumber(recording.call.remote_number)?.avatar || ''
}

function directionLabel(recording: RecordingEntry): string {
  return recording.call.direction === 'incoming'
    ? t('dashboard.incoming')
    : t('dashboard.outgoing')
}

function lineForRecording(recording: RecordingEntry) {
  return lineForKey(recording.call.line_id)
}

function recordingLineFallback(recording: RecordingEntry): string {
  return lineTagFallback(lineForRecording(recording), recording.call.line_id)
}

function statusLabel(recording: RecordingEntry): string {
  if (recording.playable) return t('recordings.playable')
  switch (recording.status) {
    case 'pending':
      return t('recordings.pending')
    case 'recording':
      return t('recordings.recording')
    case 'failed':
      return t('recordings.failed')
    default:
      return t('recordings.unplayable')
  }
}

function unavailableDetail(recording: RecordingEntry): string {
  switch (recording.status) {
    case 'pending':
      return t('recordings.notStarted')
    case 'recording':
      return t('recordings.notEnded')
    case 'failed':
      return t('recordings.incomplete')
    default:
      return t('recordings.fileUnavailable')
  }
}

function formatSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${Math.max(0.1, bytes / 1024).toFixed(1)} KB`
  return `${Math.max(0.1, bytes / (1024 * 1024)).toFixed(1)} MB`
}

function selectRecording(recording: RecordingEntry): void {
  if (!canOpen(recording)) return
  if (selectedID.value === recording.id && selectedCallID.value === recording.call_id) {
    recordingCatalogState.detail = recording
    resolved.value = true
  }
  void router.push({
    name: 'recordings',
    query: {
      selected: recording.id,
      call: recording.call_id,
      ...(favoriteOnly.value ? { favorite: '1' } : {})
    }
  })
}

function setFavoriteFilter(value: boolean): void {
  favoriteOnly.value = value
  void router.replace({
    name: 'recordings',
    query: {
      ...(selectedID.value ? { selected: selectedID.value } : {}),
      ...(selectedCallID.value ? { call: selectedCallID.value } : {}),
      ...(value ? { favorite: '1' } : {})
    }
  })
}

async function toggleRecordingFavorite(recording: RecordingEntry): Promise<void> {
  if (favoritePendingCallID.value) return
  favoritePendingCallID.value = recording.call_id
  deleteError.value = ''
  const favorite = !recording.favorite
  try {
    await setRecordingsFavorite([recording], favorite)
    if (!favorite && favoriteOnly.value && isSelected(recording)) {
      await router.replace({
        name: 'recordings',
        query: { favorite: '1' }
      })
    }
  } catch (error) {
    deleteError.value =
      error instanceof Error ? error.message : t('common.favoriteFailed')
  } finally {
    favoritePendingCallID.value = ''
  }
}

const changingLock=ref(false)
async function toggleProtection(record:RecordingEntry){
  if(!allowed.value||changingLock.value)return
  const generation=ownerGeneration,was=!!record.protected
  if(was&&!await requestConfirmation({title:words.value.confirmUnlock}))return
  if(generation!==ownerGeneration||record!==selected.value||was!==!!record.protected)return
  changingLock.value=true;deleteError.value=''
  try{await protectRecording(record,!was)}
  catch{if(generation===ownerGeneration)deleteError.value=words.value.lockFailed}
  finally{changingLock.value=false}
}
async function removeRecording(recording: RecordingEntry): Promise<void> {
  if(recording.protected){deleteError.value=words.value.locked;return}
  const generation = ownerGeneration
  const confirmed = await requestConfirmation({
    title: t('recordings.deleteConfirmTitle'),
    message: t('recordings.deleteConfirmMessage', {
      name: displayName(recording)
    }),
    confirmLabel: t('common.delete'),
    tone: 'danger'
  })
  if (!confirmed || generation !== ownerGeneration) return
  const removingSelected = isSelected(recording)
  deletingRecordingID.value = recording.id
  deleteError.value = ''
  try {
    await deleteRecording(recording.call_id, recording.id)
    if (generation === ownerGeneration && removingSelected && !selected.value && selectedID.value === recording.id) {
      await router.replace({ name: 'recordings' })
    }
  } catch (error) {
    deleteError.value =
      error instanceof Error ? error.message : t('recordings.deleteFailed')
  } finally {
    deletingRecordingID.value = ''
  }
}

async function batchDelete(): Promise<void> {
  if(batchRecordings.value.some(r=>r.protected)){deleteError.value=words.value.locked;return}
  const recordings = batchRecordings.value
  if (batchBusy.value || recordings.length === 0) return
  const generation = ownerGeneration
  const confirmed = await requestConfirmation({
    title: t('recordings.deleteSelectedTitle'),
    message: t('recordings.deleteSelectedMessage', { count: recordings.length }),
    confirmLabel: t('common.delete'),
    tone: 'danger'
  })
  if (!confirmed || generation !== ownerGeneration) return
  batchBusy.value = true
  deleteError.value = ''
  try {
    const deleted = new Set(recordings.map(recordingKey))
    const detail = selected.value
    await deleteRecordings(recordings)
    if (generation !== ownerGeneration) return
    if (detail && deleted.has(recordingKey(detail)) && !selected.value && selectedID.value === detail.id) {
      await router.replace({ name: 'recordings' })
    }
    selection.exit()
  } catch (error) {
    deleteError.value =
      error instanceof Error ? error.message : t('recordings.deleteFailed')
  } finally {
    batchBusy.value = false
  }
}

async function batchSetFavorite(favorite: boolean): Promise<void> {
  const recordings = batchRecordings.value
  if (batchBusy.value || recordings.length === 0) return
  batchBusy.value = true
  deleteError.value = ''
  try {
    await setRecordingsFavorite(recordings, favorite)
    if (!favorite && favoriteOnly.value) {
      if (recordings.some(isSelected)) {
        await router.replace({
          name: 'recordings',
          query: { favorite: '1' }
        })
      }
      selection.clear()
    }
  } catch (error) {
    deleteError.value =
      error instanceof Error ? error.message : t('common.favoriteFailed')
  } finally {
    batchBusy.value = false
  }
}

function onSelectionKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape' && selection.active.value) selection.exit()
}

function scheduleSearch(value: string): void {
  if (searchTimer !== undefined) window.clearTimeout(searchTimer)
  searchTimer = window.setTimeout(() => {
    searchTimer = undefined
    void loadRecordingEntries(value)
  }, 250)
}

watch(search, value => {
  selection.clear()
  scheduleSearch(value)
})

watch(
  () => route.query.favorite,
  value => {
    favoriteOnly.value = value === '1'
  }
)

watch([favoriteOnly, lineFilterKey], () => selection.clear())

watch(filteredRecordings, recordings => selection.reconcile(recordings))

watch(lines, availableLines => {
  if (
    lineFilterKey.value !== 'all' &&
    !availableLines.some(line => lineKey(line) === lineFilterKey.value)
  ) {
    lineFilterKey.value = 'all'
  }
  selection.clear()
})

onMounted(() => {
  setRecordingDetailVerifier(reconcileDetail)
  window.addEventListener('keydown', onSelectionKeydown)
  void waitForInitialLoad([
    () => loadBootstrap(),
    () => refreshRecordingEntries(search.value),
    () => refreshContacts()
  ])
})

onBeforeUnmount(() => {
  setRecordingDetailVerifier()
  ownerGeneration++
  recordingCatalogState.detail = null
  window.removeEventListener('keydown', onSelectionKeydown)
  if (searchTimer !== undefined) window.clearTimeout(searchTimer)
})
</script>

<template>
  <WorkspaceMasterDetail
    class="recordings-workspace"
    :has-selection="Boolean(selected)"
    :batch-selecting="selecting"
  >
    <template #list>
      <WorkspaceListHeader
        :title="t('shell.recordings')"
        compact-mode="hidden"
        :count="
          !initialLoading && recordingCatalogState.status === 'ready'
            ? filteredRecordings.length
            : undefined
        "
      />

      <CommunicationListToolbar :has-line-filter="lines.length > 1">
        <template #primary>
          <ListSelectionToggle
            :active="selecting"
            :label="t('common.selectMultiple')"
            :done-label="t('common.done')"
            :disabled="
              recordingCatalogState.status !== 'ready' ||
              recordingCatalogState.data.length === 0
            "
            @toggle="selection.toggleMode"
          />
          <SearchField
            v-model="titleQuery"
            :placeholder="t('common.search')"
          />
          <LineSelector
            v-if="lines.length > 1"
            v-model="lineFilterKey"
            class="recording-line-filter"
            :lines="lines"
            :default-line-id="defaultLineID"
            :label="t('recordings.lineFilter')"
            include-all
            filter-mode
            :all-label="t('recordings.allLines')"
            :all-description="t('recordings.allLinesDescription')"
          />
        </template>
        <template #primaryTrailing>
          <FavoriteFilterButton
            :active="favoriteOnly"
            :label="t('common.favoriteOnly')"
            @toggle="setFavoriteFilter(!favoriteOnly)"
          />
        </template>
      </CommunicationListToolbar>
      <details class="recording-archive">
        <summary class="ui-disclosure-summary">{{ words.month }} · {{ month || words.all }}<template v-if="scope"> · {{ words.search }}</template></summary>
        <div class="archive-row">
          <input v-model="month" type="month" :aria-label="words.month" />
          <button type="button" class="text-button" @click="month=''">{{ words.all }}</button>
        </div>
        <small>{{ words.archive }}</small>
        <template v-if="scope">
          <div class="archive-row">
            <SearchField v-model="noteTerm" :label="words.search" :placeholder="words.search" />
            <button class="text-button" type="button" @click="refreshNotes">{{ words.refresh }}</button>
          </div>
          <small v-if="noteFailed" role="alert">{{ words.inaccessible }}</small>
          <small v-else>{{ matching.length ? words.history : words.none }}</small>
          <div v-if="jobs.length" class="note-hits">
            <strong>{{ voice.queue }} · {{ jobs.length }}</strong>
            <button v-for="job in jobs" :key="job.call + '/' + job.segment" type="button" @click="openTranscript(job)">
              {{ voice[job.stage] }} · {{ new Date(job.at).toLocaleString(locale) }} · {{ words.open }}
            </button>
          </div>
          <div class="note-hits">
            <button v-for="note in matching" :key="note.call + '/' + note.segment" type="button" @click="openTranscript(note)">
              <small>{{ new Date(note.at).toLocaleString(locale) }} · {{ words.open }}</small>
              <span>{{ note.transcript }}</span>
            </button>
          </div>
        </template>
      </details>
      <p v-if="deleteError" class="field-error recording-delete-error" role="alert">
        {{ deleteError }}
      </p>

      <LoadingSkeletonBoundary
        :loading="initialLoading || recordingCatalogState.status === 'loading'"
      >
        <template #skeleton>
          <ListSkeleton :label="t('recordings.loading')" />
        </template>
        <StatePanel
          v-if="recordingCatalogState.status === 'forbidden'"
          state="forbidden"
          :title="t('recordings.forbidden')"
          :detail="recordingCatalogState.error"
        />
        <StatePanel
          v-else-if="recordingCatalogState.status === 'error'"
          state="error"
          :title="t('recordings.loadFailed')"
          :detail="recordingCatalogState.error"
          retryable
          @retry="loadRecordingEntries(search, true)"
        />
        <div v-else class="item-list">
        <StatePanel
          v-if="
            filteredRecordings.length === 0 &&
            !recordingCatalogPagination.hasMore &&
            !recordingCatalogPagination.loadingMore
          "
          state="empty"
          :title="
            search || favoriteOnly || lineFilterKey !== 'all'
              ? t('recordings.noMatches')
              : t('recordings.empty')
          "
        />
        <template v-else>
          <SelectableListRow
            v-for="recording in filteredRecordings"
            :key="recordingKey(recording)"
            :active="selecting"
            :selected="selection.has(recording)"
            :arriving="recordingArrivals.isArriving(recordingKey(recording))"
            :label="t('common.selectItem', { name: displayName(recording) })"
            @toggle="selection.toggle(recording)"
          >
            <SwipeActionRow
              :delete-label="t('common.delete')"
              :disabled="
                selecting ||
                Boolean(deletingRecordingID) ||
                favoritePendingCallID === recording.call_id
              "
              @delete="removeRecording(recording)"
            >
              <button
                class="list-item recording-list-item"
                :class="{ 'is-selected': isSelected(recording) }"
                type="button"
                @click="selectRecording(recording)"
              >
                <ListItemAvatarStatus class="recording-list-item__avatar">
                  <CommunicationAvatar
                    channel="recording"
                    :name="displayName(recording)"
                    :address="recordingDisplayNumber(recording)"
                    :src="avatar(recording)"
                    :contact-bound="Boolean(
                      recording.call.contact_id ||
                        contactForNumber(recording.call.remote_number)
                    )"
                    :muted="!recording.playable"
                  />
                </ListItemAvatarStatus>
                <span class="list-item__content">
                  <strong>{{ displayName(recording) }}</strong>
                  <span class="recording-list-item__meta">
                    <LineTag multiline
                      :line="lineTagLine(lineForRecording(recording), recording.call.line_id)"
                      :fallback="recordingLineFallback(recording)"
                    />
                    <small>
                      {{ directionLabel(recording) }} ·
                      {{
                        recording.playable
                          ? formatDuration(recording.duration_seconds)
                          : statusLabel(recording)
                      }}
                    </small>
                  </span>
                </span>
                <ListItemStatusRail
                  :date="formatRelativeDate(recording.recorded_at)"
                  :date-time="recording.recorded_at"
                >
                  <template #favorite>
                    <Star
                      v-if="recording.favorite"
                      class="recording-list-item__favorite"
                      :size="15"
                      fill="currentColor"
                      :aria-label="t('common.favorite')"
                    />
                  </template>
                </ListItemStatusRail>
              </button>
            </SwipeActionRow>
          </SelectableListRow>
        </template>
        <InfiniteScrollTrigger
          :has-more="recordingCatalogPagination.hasMore"
          :loading="recordingCatalogPagination.loadingMore"
          :error="recordingCatalogPagination.error"
          :loading-label="t('recordings.loading')"
          :retry-label="t('common.retry')"
          @load="loadMoreRecordingEntries"
        />
        </div>
      </LoadingSkeletonBoundary>
      <BatchActionBar
        v-if="selecting"
        :selected="selectionCount"
        :total="filteredRecordings.length"
        :selected-label="t('common.selectedCount', { count: selectionCount })"
        :select-all-label="t('common.selectAll')"
        :clear-all-label="t('common.clearAll')"
        :done-label="t('common.done')"
        :busy="batchBusy"
        @select-all="selection.selectAll(filteredRecordings)"
        @done="selection.exit"
      >
        <button
          v-if="batchRecordings.length > 0"
          type="button"
          :disabled="batchBusy"
          :title="
            batchAllFavorite
              ? t('common.unfavorite')
              : t('common.favorite')
          "
          @click="batchSetFavorite(!batchAllFavorite)"
        >
          <Star
            :size="17"
            :fill="batchAllFavorite ? 'currentColor' : 'none'"
          />
          <span>
            {{
              batchAllFavorite
                ? t('common.unfavorite')
                : t('common.favorite')
            }}
          </span>
        </button>
        <button
          v-if="batchRecordings.length > 0"
          class="is-danger"
          type="button"
          :disabled="batchBusy"
          :title="t('common.delete')"
          @click="batchDelete"
        >
          <Trash2 :size="17" />
          <span>{{ t('common.delete') }}</span>
        </button>
      </BatchActionBar>
    </template>

    <template #detail>
      <WorkspaceDetailPane
        :content-key="initialLoading || skeletonPreviewEnabled ? null : selected?.id"
      >
        <template v-if="selected">
          <WorkspaceDetailHeader>
          <template #identity>
            <ContactHeaderIdentity
              channel="recording"
              :name="displayName(selected)"
              :number="recordingDisplayNumber(selected)"
              :avatar="avatar(selected)"
              :contact-bound="Boolean(selected.call.contact_id || selectedContact)"
              :muted="!selected.playable"
              :line="lineTagLine(lineForRecording(selected), selected.call.line_id)"
              :line-fallback="recordingLineFallback(selected)"
            />
          </template>
          <template #actions>
            <WorkspaceDetailActions>
              <template #primary>
                <button
                  v-if="isContactPhoneCandidate(selected.call.remote_number)"
                  class="workspace-detail-command workspace-detail-command--primary"
                  type="button"
                  :disabled="Boolean(dialUnavailable)"
                  :title="dialUnavailable || t('dashboard.callBack')"
                  :aria-label="t('calls.callBackName', { name: displayName(selected) })"
                  @click="callBack(selected)"
                >
                  <Phone :size="17" />
                  <span>{{ t('dashboard.callBack') }}</span>
                </button>
                <FavoriteActionButton
                  :active="selected.favorite"
                  :disabled="Boolean(favoritePendingCallID)"
                  :activate-label="t('common.favorite')"
                  :deactivate-label="t('common.unfavorite')"
                  @toggle="toggleRecordingFavorite(selected)"
                />
              </template>
              <template #secondary>
                <ContactNumberActions
                  :number="selected.call.remote_number"
                  :contact="selectedContact"
                  compact
                />
                <button
                  class="icon-button icon-button--danger desktop-delete-action"
                  type="button"
                  :disabled="Boolean(deletingRecordingID)"
                  :title="t('recordings.delete')"
                  @click="removeRecording(selected)"
                >
                  <Trash2 :size="18" />
                </button>
              </template>
            </WorkspaceDetailActions>
          </template>
        </WorkspaceDetailHeader>

        <div class="recording-detail">
          <section class="recording-player" :aria-label="t('recordings.playback')">
            <template v-if="selected.playable && selected.download_url">
              <RecordingPlayer
                :key="recordingKey(selected)"
                class="recording-player__controls"
                :src="selected.download_url"
                :cues="transcript?.cues"
                :expected-seconds="selected.duration_seconds"
                :label="t('recordings.playback')"
              />
              <a
                class="icon-button recording-download"
                :href="selected.download_url"
                :download="`modemdeck-${selected.id}.ogg`"
                :title="t('recordings.download')"
                :aria-label="t('recordings.download')"
              >
                <Download :size="19" />
              </a>
            </template>
            <StatePanel
              v-else
              state="empty"
              :title="t('recordings.noPlayableSegment')"
              :detail="unavailableDetail(selected)"
            />
          </section>

          <RecordingAudit :recording="selected" />

          <section v-if="selected.protected||allowed&&selected.playable" class="transcription">
            <div class="archive-row">
              <small>{{selected.protected?words.locked:words.protectedHint}}</small>
              <button v-if="allowed" type="button" class="secondary-button" :disabled="changingLock" :aria-pressed="!!selected.protected" @click="toggleProtection(selected)">{{selected.protected?words.unlock:words.lock}}</button>
            </div>
          </section>
          <section v-if="scope && selected.playable" class="transcription">
            <div class="archive-row">
              <strong>{{ words.text }}</strong>
              <button v-if="task || transcript" type="button" class="text-button" :disabled="pending" @click="changeTranscript(selected,'delete')">
                {{ processing ? voice.cancel : voice.remove }}
              </button>
              <button type="button" class="secondary-button"
                :disabled="pending || processing || !permitted || !board?.ready || selected.size_bytes > 24*1024*1024"
                @click="changeTranscript(selected,'queue')">
                {{ processing ? words.busy : transcript || task ? words.retry : words.transcribe }}
              </button>
            </div>
            <div v-if="task && processing" role="status">
              <progress :max="4" :value="['queued','reading','recognizing','saving'].indexOf(task.stage) + 1" />
              {{ voice[task.stage] }}
            </div>
            <small v-if="failure || task?.stage === 'failed'" role="alert">{{ failure === 'busy' ? voice.busy : words.failed }}</small>
            <small v-if="selected.size_bytes > 24*1024*1024">{{ words.oversized }}</small>
            <small v-else-if="noteFailed" role="alert">{{ words.inaccessible }} <button class="text-button" type="button" @click="refreshNotes">{{ words.refresh }}</button></small>
            <small v-else-if="board && !permitted"><RouterLink to="/assistant">{{ voice.grant }}</RouterLink></small>
            <small v-else-if="board && !board.ready">{{ words.unavailable }}</small>
            <RecordingBrief v-if="transcript" :note="transcript" :contact="displayName(selected)" />
            <small>{{ voice.privacy }}</small>
          </section>
          <section class="detail-section detail-facts">
            <h3>{{ t('recordings.details') }}</h3>
            <dl>
              <div>
                <dt>{{ t('dashboard.time') }}</dt>
                <dd>{{ formatDateTime(selected.recorded_at) }}<template v-if="homeTime(selected.recorded_at, copy.beijing)"> · {{ homeTime(selected.recorded_at, copy.beijing) }}</template></dd>
              </div>
              <div>
                <dt>{{ t('dashboard.duration') }}</dt>
                <dd>{{ formatDuration(selected.duration_seconds) }}</dd>
              </div>
              <div>
                <dt>{{ t('dashboard.direction') }}</dt>
                <dd>{{ directionLabel(selected) }}</dd>
              </div>
              <div>
                <dt>{{ t('dashboard.line') }}</dt>
                <dd>
                  <LineTag
                    :line="lineTagLine(lineForRecording(selected), selected.call.line_id)"
                    :fallback="recordingLineFallback(selected)"
                  />
                </dd>
              </div>
              <div>
                <dt>{{ t('recordings.size') }}</dt>
                <dd>{{ formatSize(selected.size_bytes) }}</dd>
              </div>
              <div>
                <dt>{{ t('recordings.relatedCall') }}</dt>
                <dd>
                  <RouterLink
                    class="recording-call-link"
                    :to="{ name: 'calls', query: { selected: selected.call.id } }"
                  >
                    {{ formatDateTime(selected.call.started_at) }}
                  </RouterLink>
                </dd>
              </div>
            </dl>
          </section>
          </div>
        </template>
        <template #empty>
          <LoadingSkeletonBoundary :loading="initialLoading">
            <template #skeleton>
              <WorkspaceDetailSkeleton
                :label="t('recordings.loading')"
                shape="recording"
              />
            </template>
            <StatePanel
              v-if="selectedID && recordingCatalogState.status === 'ready'"
              state="empty"
              :title="t('recordings.notInResults')"
            />
            <CommunicationStart v-else :title="t('recordings.select')" :stats="recordingCatalogState.status === 'ready' && !recordingCatalogPagination.hasMore ? [
              { label: t('shell.recordings'), value: filteredRecordings.length },
              { label: t('recordings.playable'), value: filteredRecordings.filter(recording => recording.playable).length },
              { label: t('common.favorite'), value: filteredRecordings.filter(recording => recording.favorite).length }
            ] : undefined">
              <template #icon><AudioLines :size="30" /></template>
              <RouterLink class="secondary-button" to="/communication/audio?from=recordings">{{ t('settings.audio') }}</RouterLink>
            </CommunicationStart>
          </LoadingSkeletonBoundary>
        </template>
      </WorkspaceDetailPane>
    </template>
  </WorkspaceMasterDetail>
</template>

<style scoped>
.recording-archive {padding:0 16px 8px;max-height:40dvh;overflow:auto;flex-shrink:0;font-size:13px}
.archive-row {display:flex;align-items:center;justify-content:space-between;flex-wrap:wrap;gap:8px;margin-block:10px}
.archive-row input {min-width:0;max-width:100%;background:var(--surface);color:var(--text);border-radius:10px;border:1px solid var(--border);padding:7px}
.recording-archive small, .transcription small {display:block;color:var(--muted);line-height:1.6;overflow-wrap:anywhere}
.note-hits button {display:grid;grid-template-columns:minmax(0,1fr);width:100%;text-align:start;padding:10px;border-top:1px solid var(--border);background:transparent}
.note-hits button:hover {background:var(--surface-hover)}
.note-hits span {overflow:hidden;text-overflow:ellipsis;white-space:nowrap;color:var(--text)}
.transcription {width:min(760px,100%);padding:12px 16px;border-radius:14px;border:1px solid var(--border);margin:0 0 18px}
.transcription p {max-height:34dvh;overflow:auto;white-space:pre-wrap;overflow-wrap:anywhere;line-height:1.7}

.recording-list-item {
  cursor: pointer;
}

.recording-list-item__meta {
  display: flex;
  flex-wrap: wrap;
  min-width: 0;
  align-items: center;
  gap: 6px;
}

.recording-list-item__meta small {
  min-width: min(100%, 6rem);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.recording-list-item__favorite {
  flex: 0 0 auto;
  color: var(--favorite);
}

.recording-detail {
  min-height: 0;
  padding: 26px;
  overflow-y: auto;
}

.recording-player {
  display: flex;
  width: min(760px, 100%);
  min-height: 92px;
  align-items: center;
  gap: 14px;
  margin-bottom: 30px;
  padding: 18px 0;
  border-top: 1px solid var(--border);
  border-bottom: 1px solid var(--border);
}

.recording-player__controls {
  min-width: 0;
  flex: 1;
}

.recording-player .state-panel {
  min-height: 150px;
  padding: 18px;
}

.recording-download {
  border: 1px solid var(--border);
}

.recording-call-link {
  color: var(--accent-strong);
  font-weight: 650;
}

.recording-call-link:hover {
  text-decoration: underline;
}

.recording-delete-error {
  margin: 0 16px 8px;
}

@media (max-width: 1100px) {
  .desktop-delete-action {
    display: none;
  }
}

@media (max-width: 560px) {
  .recording-detail {
    padding: 18px 14px;
  }
}
</style>
