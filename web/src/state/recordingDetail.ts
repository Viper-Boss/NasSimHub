import { gateway } from '../api/client'
import { translate } from '../i18n'
import {
  accessLost, recordingCatalogOwner, recordingCatalogPagination,
  recordingCatalogState, recordingKey, invalidateDeletedRecordingReads, recordingListState
} from './recording'

// A fresh cursor invalidates the old pages, not the recording being played.
// Check only that call when the segment falls outside the new first page.
export async function reconcileDetail(hasMore: boolean, isCurrent: () => boolean): Promise<void> {
  const detail = recordingCatalogState.detail
  if (!detail) return
  const key = recordingKey(detail)
  const updated = recordingCatalogState.data.find(entry => recordingKey(entry) === key)
  if (updated || !hasMore) {
    recordingCatalogState.detail = updated ?? null
    return
  }

  const current = () => isCurrent() &&
    recordingCatalogState.detail && recordingKey(recordingCatalogState.detail) === key
  const dropDetail = () => {
    recordingCatalogState.detail = null
    recordingCatalogState.data = recordingCatalogState.data.filter(entry => recordingKey(entry) !== key)
    // An older page still in flight must not reinsert the removed segment.
    recordingCatalogPagination.generation += 1
    recordingCatalogPagination.loadingMore = false
  }
  try {
    const segments = await gateway.listCallRecordings(detail.call_id)
    if (!current()) return
    const match = segments.find(segment => recordingKey(segment) === key)
    if (!match) {
      dropDetail()
    } else if (recordingCatalogState.detail === detail) {
      // The catalog also checks file availability. A ready segment alone
      // cannot turn a non-playable catalog entry into a playable one.
      recordingCatalogState.detail = {
        ...match, playable: detail.playable && match.playable,
        call: detail.call, favorite: detail.favorite
      }
    }
  } catch (error) {
    if (!current()) return
    if (accessLost(error)) dropDetail()
    // Keep already authorized playback through a transient network failure.
    recordingCatalogState.error = translate('runtime.callRecordingsLoadFailed')
  }
}

export async function protectRecording(recording:{call_id:string;id:string},enabled:boolean){
  const owner=recordingCatalogOwner()
  await gateway.updateRecordings(enabled?'protect':'unprotect',[recording])
  if(owner!==recordingCatalogOwner())return
  for(const item of [recordingCatalogState.detail,...recordingCatalogState.data]){
    if(item&&recordingKey(item)===recordingKey(recording))item.protected=enabled
  }
}

export async function setRecordingsFavorite(
  recordings: Array<{ call_id: string; id: string }>,
  favorite: boolean
): Promise<void> {
  const unique = Array.from(
    new Map(recordings.map(recording => [recordingKey(recording), recording])).values()
  )
  if (unique.length === 0) return
  const owner = recordingCatalogOwner()
  await gateway.updateRecordings(
    favorite ? 'favorite' : 'unfavorite',
    unique
  )
  if (owner !== recordingCatalogOwner()) return
  const selectedCallIDs = new Set(unique.map(recording => recording.call_id))
  const detail = recordingCatalogState.detail
  if (detail && selectedCallIDs.has(detail.call_id)) detail.favorite = favorite
  for (const recording of recordingCatalogState.data) {
    if (selectedCallIDs.has(recording.call_id)) recording.favorite = favorite
  }
}

export async function deleteRecording(
  callID: string,
  recordingID: string
): Promise<void> {
  await deleteRecordings([{ call_id: callID, id: recordingID }])
}

export async function deleteRecordings(
  recordings: Array<{ call_id: string; id: string }>
): Promise<void> {
  const unique = Array.from(
    new Map(recordings.map(recording => [recordingKey(recording), recording])).values()
  )
  if (unique.length === 0) return
  const owner = recordingCatalogOwner()
  await gateway.updateRecordings('delete', unique)
  if (owner !== recordingCatalogOwner()) return
  invalidateDeletedRecordingReads()
  const deleted = new Set(unique.map(recordingKey))
  if (recordingCatalogState.detail && deleted.has(recordingKey(recordingCatalogState.detail))) {
    recordingCatalogState.detail = null
  }
  recordingCatalogState.data = recordingCatalogState.data.filter(
    recording => !deleted.has(recordingKey(recording))
  )
  if (recordingListState.status === 'ready' &&
      unique.some(item => item.call_id === recordingListState.callID)) {
    recordingListState.data = recordingListState.data.filter(
      recording => !deleted.has(recordingKey(recording))
    )
  }
}
