<script setup lang="ts">
import { tileStyle } from "../state/hubTileActions"
import { computed, defineAsyncComponent, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import {
  AlertCircle,
  ArrowLeft,
  ChartNoAxesCombined,
  ChevronRight,
  ArrowUpRight,
  Send,
  Smartphone,
  House,
  Inbox,
  Mail,
  MailOpen,
  MessageSquareText,
  Phone,
  PhoneMissed,
  RadioTower,
  Star,
  Trash2,
  UserPlus
} from '@lucide/vue'
import BatchActionBar from '../components/BatchActionBar.vue'
import type {
  CallRecord,
  Contact,
  ContactInput,
  LineSummary,
  MessageThread
} from '../api/types'
import BaseAvatar from '../components/BaseAvatar.vue'
import CallHistoryListItem from '../components/CallHistoryListItem.vue'
import ContactEditor from '../components/ContactEditor.vue'
import MessageThreadListItem from '../components/MessageThreadListItem.vue'
import DeviceCardGrid from '../components/DeviceCardGrid.vue'
import NetworkGlobeCard from '../components/NetworkGlobeCard.vue'
import DHTMeshCard from '../components/DHTMeshCard.vue'
import WireGuardTrafficCard from '../components/WireGuardTrafficCard.vue'
// Loaded on demand. The card sits below the fold at the foot of the page, it
// renders for administrators only, and the startup budget has roughly a
// kilobyte of headroom -- so its code and its strings arrive when it does
// rather than in the shell every visitor downloads.
const SoftwareUpdateCard = defineAsyncComponent(
  () => import('../components/SoftwareUpdateCard.vue')
)
// Lazy for the same reasons: below the fold, administrators only, and the
// startup budget has about a kilobyte of headroom.
const ModuleSecurityCard = defineAsyncComponent(
  () => import('../components/ModuleSecurityCard.vue')
)
import { wireGuardUnlockState } from '../state/wireguardUnlock'
import ListSkeleton from '../components/ListSkeleton.vue'
import ListSelectionToggle from '../components/ListSelectionToggle.vue'
import SelectableListRow from '../components/SelectableListRow.vue'
import StatePanel from '../components/StatePanel.vue'
import SwipeActionRow from '../components/SwipeActionRow.vue'
import TrafficSummary from '../components/TrafficSummary.vue'
import SystemMetricsStrip from '../components/SystemMetricsStrip.vue'
import { deviceGroupLabels } from '../i18n/deviceGroupLabels'
import {
  dashboardDevices,
  deviceSource,
  type DashboardDevice
} from '../state/dashboardDevices'
import { acquireNodeFleet, nodeFleetState, releaseNodeFleet } from '../state/nodeFleet'
import { fixtureMode, writeJSON } from '../api/client'
import { elapsed, homeVoice, imsText, vitalsWords, warnings as nodeWarnings } from '../i18n/fleetVitals'
import { homeSignalBars, moduleRows, nodeSignal, readModuleRoutes } from '../state/moduleContacts'
import HomeSignal from '../components/HomeSignal.vue'
import { sessionState } from '../state/session'
import {
  acquireSystemMetrics,
  releaseSystemMetrics,
  systemMetricsState
} from '../state/systemMetrics'
import LoadingSkeletonBoundary from '../components/skeletons/LoadingSkeletonBoundary.vue'
import SectionSkeleton from '../components/skeletons/SectionSkeleton.vue'
import WorkspaceDetailSkeleton from '../components/skeletons/WorkspaceDetailSkeleton.vue'
import WorkspaceListHeader from '../components/workspace/WorkspaceListHeader.vue'
import WorkspaceMasterDetail from '../components/workspace/WorkspaceMasterDetail.vue'
import {
  useCommunicationActivity,
  type CommunicationActivity
} from '../composables/useCommunicationActivity'
import { useDurablePageRefresh } from '../composables/useDurablePageRefresh'
import { useInitialLoadBarrier } from '../composables/useInitialLoadBarrier'
import { useListSelection } from '../composables/useListSelection'
import { skeletonPreviewEnabled } from '../composables/useSkeletonPreview'
import { messageThreadReference } from '../router/messageRoute'
import { requestConfirmation } from '../state/confirmation'
import { showSuccess } from '../state/feedback'
import { selectDeviceConfiguration } from '../state/deviceConfiguration'
import { loadNetwork, networkState } from '../state/network'
import {
  forgetCallRecordings,
  recordingCatalogState,
  refreshRecordingWorkspace
} from '../state/recording'
import { openDialer } from '../state/ui'
import CallsView from './CallsView.vue'
import MessagesView from './MessagesView.vue'
import {
  bootstrapResource,
  callsResource,
  capabilityReason,
  contactEditingAvailable,
  contactForNumber,
  contactsResource,
  deleteCall,
  deleteCalls,
  deleteMessageThread,
  deleteMessageThreads,
  devicesResource,
  displayPhoneNumber,
  lineCanPlaceVoiceCall,
  lineForKey,
  lineKey,
  loadBootstrap,
  loadCalls,
  loadContacts,
  loadDevices,
  loadThreads,
  markMissedCallRead,
  markMissedCallUnread,
  markThreadRead,
  markThreadsRead,
  markThreadsUnread,
  presentModuleLines,
  recentIncomingThreadKeys,
  refreshCalls,
  refreshContacts,
  refreshThreads,
  saveContact,
  setCallsFavorite,
  setThreadsFavorite,
  threadReadErrors,
  threadIsUnread,
  threadsResource,
  updateMissedCallsReadState
} from '../state/workspace'
import {
  isMessagingServiceReady,
  isRegisteredNetwork,
  isVoiceServiceReady
} from '../utils/operatorNetwork'
import { formatRelativeDate, primaryPhone, primaryPhoneDestination } from '../utils/format'
import { lineDisplayLabel, lineTagFallback, lineTagLine } from '../utils/lineIdentity'
import GatewayOverview from '../components/GatewayOverview.vue'
import { accessTechnologyLabel } from '../utils/phoneRegion'
import { skin } from '../state/appearance'
import { daily, mostRecent } from '../components/daily/api'
import { dailyCopy } from '../components/daily/copy'
import { useFeed } from '../components/followups/useFeed'
import { useStamp } from '../components/followups/presentation'
// Only the skins need it; the classic home page stays in this view.
const SkinHome = defineAsyncComponent(() => import('../components/SkinHome.vue'))
const FollowupEntry = defineAsyncComponent(() => import('../components/followups/FollowupEntry.vue'))

const route = useRoute()
const router = useRouter()
const { t, locale } = useI18n()
const deviceGroupCopy = computed(() => deviceGroupLabels(String(locale.value)))
onMounted(() => { acquireSystemMetrics() })
onBeforeUnmount(() => { releaseSystemMetrics() })
const composingMessage = ref(false)
const messageComposeRecipient = ref('')
const messageComposeRecipientName = ref('')
const messageComposeLineKey = ref('')

const lines = computed(() => bootstrapResource.data?.lines || [])
const moduleLines = computed(() => presentModuleLines(lines.value, devicesResource.data))
const presentModules = computed(() =>
  presentModuleLines(lines.value, devicesResource.data)
)
// ---------------------------------------------------------------------------
// One card group per device that is here now
// ---------------------------------------------------------------------------
//
// The node list is administrators-only, so only an administrator's dashboard
// reads it; everyone else is shown a Node by the line it contributes, with the
// figures they may not read marked as such.
const isAdmin = computed(() => sessionState.role === 'admin')

const dashboardDeviceList = computed(() =>
  dashboardDevices({
    lines: moduleLines.value,
    admin: isAdmin.value,
    fleetStatus: nodeFleetState.status,
    nodes: nodeFleetState.nodes
  })
)

function deviceGroupTitle(device: DashboardDevice): string {
  return lineDisplayLabel(device.line)
}

function deviceGroupTag(device: DashboardDevice): string {
  if (device.kind === 'node') {
    const name = device.node?.display_name || ''
    return name && name !== device.nodeID ? `${name} · ${device.nodeID}` : device.nodeID
  }
  // The last four digits are enough to tell two modules apart; the full IMEI
  // stays behind the reveal control on the module card.
  return device.line.device_imei ? `····${device.line.device_imei.slice(-4)}` : ''
}

/**
 * Each group with the ONE metrics object all of its cards read. Built here,
 * once per device, so the strip and the card field of a group cannot be handed
 * different devices' figures -- and so no card has a way to go and fetch its
 * own.
 */
const deviceGroups = computed(() => {
  const hostCount = dashboardDeviceList.value.filter(device => device.kind === 'host').length
  return dashboardDeviceList.value.map(device => ({
    device,
    title: deviceGroupTitle(device),
    tag: deviceGroupTag(device),
    source: deviceSource(device, {
      admin: isAdmin.value,
      hostCount,
      host: systemMetricsState,
      fleetStatus: nodeFleetState.status,
      sources: nodeFleetState.sources
    })
  }))
})

const contactLines = computed(() => lines.value.filter(line => Boolean(lineKey(line))))
const defaultLineID = computed(
  () => bootstrapResource.data?.line_settings.default_line_id || ''
)
const selectionKey = computed(() =>
  typeof route.query.item === 'string' ? route.query.item : ''
)
const backLabel = computed(() =>
  route.query.from === 'settings' ? t('settings.back') : t('dashboard.backHome')
)
const showLanding = computed(() => !selectionKey.value && !composingMessage.value)
const hasSelection = computed(() =>
  composingMessage.value || Boolean(selectionKey.value && selectionKey.value !== 'activity')
)
const overviewSelected = computed(
  () =>
    !composingMessage.value &&
    (!selectionKey.value || selectionKey.value === 'overview' || selectionKey.value === 'activity')
)
const dialUnavailable = computed(() => capabilityReason('dial'))
const messageUnavailable = computed(() => capabilityReason('message'))
const contactEditorOpen = ref(false)
const contactSaving = ref(false)
const contactEditorError = ref('')
const activityMutationError = ref('')
const deletingActivityKey = ref('')
const batchBusy = ref(false)
const selection = useListSelection<CommunicationActivity>(activity => activity.key)
const selecting = selection.active
const selectionCount = selection.count
const { loading: initialLoading, waitFor: waitForInitialLoad } = useInitialLoadBarrier()
useDurablePageRefresh(
  () => Promise.all([
    refreshCalls(),
    refreshThreads(),
    refreshContacts(),
    refreshRecordingWorkspace(false)
  ]),
  { pairedReads: true, enabled: () => route.name === 'dashboard' }
)
const unreadMessages = computed(() =>
  threadsResource.data.reduce(
    (total, thread) =>
      total + Math.max(thread.unread_count, thread.marked_unread ? 1 : 0),
    0
  )
)
const missedCalls = computed(
  () => callsResource.data.filter(call => call.missed && !call.read).length
)
const onlineModules = computed(
  () => presentModules.value.filter(line => isRegisteredNetwork(line)).length
)
const callReadyLines = computed(() => {
  if (bootstrapResource.data?.capabilities.webrtc_audio !== true) return 0
  return lines.value.filter(
    line =>
      isVoiceServiceReady(line) &&
      lineCanPlaceVoiceCall(line)
  ).length
})
const messageReadyLines = computed(
  () =>
    lines.value.filter(
      line =>
        isMessagingServiceReady(line) &&
        (line.capabilities?.message === true ||
          line.capabilities?.messaging === true)
    ).length
)
const trafficSnapshot = computed(() => networkState.snapshot)
const todayTraffic = computed(
  () =>
    (trafficSnapshot.value?.today_total.rx_bytes || 0) +
    (trafficSnapshot.value?.today_total.tx_bytes || 0)
)
const monthTraffic = computed(
  () =>
    (trafficSnapshot.value?.month_total.rx_bytes || 0) +
    (trafficSnapshot.value?.month_total.tx_bytes || 0)
)
const connectedNetworkLines = computed(
  () => trafficSnapshot.value?.lines.filter(line => line.connected).length || 0
)
const runningProxies = computed(
  () => trafficSnapshot.value?.proxies.filter(proxy => proxy.running).length || 0
)

function networkRuntime(line: LineSummary) {
  const id = lineKey(line)
  return trafficSnapshot.value?.lines.find(runtime => runtime.line_id === id)
}

const homeFigures = computed(() => {
  const ready = bootstrapResource.status === 'ready'
  const traffic = trafficSnapshot.value?.available && !networkState.error
  return {
    unread: threadsResource.status === 'ready' ? unreadMessages.value : null,
    missed: callsResource.status === 'ready' ? missedCalls.value : null,
    online: ready ? onlineModules.value : null,
    present: presentModules.value.length,
    callReady: ready ? callReadyLines.value : null,
    messageReady: ready ? messageReadyLines.value : null,
    month: traffic ? formatBytes(monthTraffic.value) : '—',
    today: traffic ? formatBytes(todayTraffic.value) : '—'
  }
})

const {
  activities,
  isArriving: activityIsArriving
} = useCommunicationActivity({
  calls: callsResource,
  threads: threadsResource,
  recentIncomingThreadKeys
})
const recentMessages = computed(() =>
  activities.value.filter(activity => activity.kind === 'message').slice(0, 4)
)
const batchActivities = computed(() => selection.selected(activities.value))
const batchMessageActivities = computed(() =>
  batchActivities.value.filter(
    (activity): activity is Extract<CommunicationActivity, { kind: 'message' }> =>
      activity.kind === 'message'
  )
)
const batchCallActivities = computed(() =>
  batchActivities.value.filter(
    (activity): activity is Extract<CommunicationActivity, { kind: 'call' }> =>
      activity.kind === 'call'
  )
)
const batchMissedCallActivities = computed(() =>
  batchCallActivities.value.filter(activity => activity.call.missed)
)
const batchHasReadState = computed(
  () =>
    batchMessageActivities.value.length > 0 ||
    batchMissedCallActivities.value.length > 0
)
const batchHasUnread = computed(
  () =>
    batchMessageActivities.value.some(activity =>
      threadIsUnread(activity.thread)
    ) ||
    batchMissedCallActivities.value.some(activity => !activity.call.read)
)
const batchAllFavorite = computed(
  () =>
    batchActivities.value.length > 0 &&
    batchMessageActivities.value.every(activity => activity.thread.favorite) &&
    batchCallActivities.value.every(activity => activity.call.favorite)
)

const selectedActivity = computed(() =>
  activities.value.find(activity => activity.key === selectionKey.value)
)
const selectedCall = computed(() =>
  selectedActivity.value?.kind === 'call' ? selectedActivity.value.call : undefined
)
const selectedThread = computed(() =>
  selectedActivity.value?.kind === 'message' ? selectedActivity.value.thread : undefined
)
const activityLoading = computed(
  () =>
    initialLoading.value ||
    ((callsResource.status === 'idle' ||
      callsResource.status === 'loading' ||
      threadsResource.status === 'idle' ||
      threadsResource.status === 'loading') &&
      activities.value.length === 0)
)
const activityErrors = computed(() =>
  [
    callsResource.status === 'error' || callsResource.status === 'forbidden'
      ? callsResource.error || t('dashboard.loadCallsFailed')
      : '',
    threadsResource.status === 'error' || threadsResource.status === 'forbidden'
      ? threadsResource.error || t('dashboard.loadMessagesFailed')
      : ''
  ].filter(Boolean)
)
const activityRetryable = computed(
  () => callsResource.status === 'error' || threadsResource.status === 'error'
)
const favoriteContacts = computed(() =>
  contactsResource.data
    .filter(contact => contact.favorite)
    .slice(0, 6)
)

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  const units = ['KB', 'MB', 'GB', 'TB', 'PB']
  let value = bytes / 1024
  let unit = units[0]
  for (let index = 1; index < units.length && value >= 1024; index += 1) {
    value /= 1024
    unit = units[index]
  }
  const precision = value >= 100 ? 0 : value >= 10 ? 1 : 2
  return `${value.toFixed(precision)} ${unit}`
}

function callName(call: CallRecord): string {
  return (
    call.display_name ||
    contactForNumber(call.remote_number)?.display_name ||
    displayPhoneNumber(call.remote_number, call.line_id)
  )
}

function threadName(thread: MessageThread): string {
  return (
    thread.contact_name ||
    contactForNumber(thread.peer)?.display_name ||
    displayPhoneNumber(thread.peer, thread.line_id)
  )
}

function lineForCall(call: CallRecord): LineSummary | undefined {
  return lineForKey(call.line_id)
}

function lineForThread(thread: MessageThread): LineSummary | undefined {
  return lineForKey(thread.line_id)
}

function avatarForNumber(number: string): string {
  return contactForNumber(number)?.avatar || ''
}

function callLineFallback(call: CallRecord): string {
  return lineTagFallback(lineForCall(call), call.line_id)
}

function threadLineFallback(thread: MessageThread): string {
  return lineTagFallback(lineForThread(thread), thread.line_id)
}

function activityHasReadState(activity: CommunicationActivity): boolean {
  return activity.kind === 'message' || activity.call.missed
}

function activityIsUnread(activity: CommunicationActivity): boolean {
  return activity.kind === 'message'
    ? threadIsUnread(activity.thread)
    : activity.call.missed && !activity.call.read
}

function hasPlayableRecording(call: CallRecord): boolean {
  return recordingCatalogState.data.some(
    recording => recording.call_id === call.id && recording.playable
  )
}

function recordingCount(call: CallRecord): number {
  return recordingCatalogState.data.filter(recording => recording.call_id === call.id).length
}

async function markActivityRead(activity: CommunicationActivity): Promise<void> {
  activityMutationError.value = ''
  if (activity.kind === 'message') {
    const marked = await markThreadRead(activity.thread)
    if (!marked) {
      activityMutationError.value =
        threadReadErrors[activity.thread.key] || t('runtime.requestFailed')
    }
    return
  }

  try {
    await markMissedCallRead(activity.call)
  } catch (error) {
    activityMutationError.value = t('calls.markReadFailed', {
      error: error instanceof Error ? error.message : String(error)
    })
  }
}

async function markActivityUnread(activity: CommunicationActivity): Promise<void> {
  activityMutationError.value = ''
  try {
    if (selectionKey.value === activity.key) {
      await router.replace({ name: 'dashboard' })
    }
    if (activity.kind === 'message') {
      await markThreadsUnread([activity.thread])
    } else {
      await markMissedCallUnread(activity.call)
    }
  } catch (error) {
    activityMutationError.value =
      error instanceof Error ? error.message : t('runtime.requestFailed')
  }
}

function toggleActivityRead(activity: CommunicationActivity): Promise<void> {
  return activityIsUnread(activity)
    ? markActivityRead(activity)
    : markActivityUnread(activity)
}

async function removeActivity(activity: CommunicationActivity): Promise<void> {
  const callRecordings =
    activity.kind === 'call' ? recordingCount(activity.call) : 0
  const confirmed = await requestConfirmation({
    title:
      activity.kind === 'message'
        ? t('messages.deleteConfirmTitle')
        : t('calls.deleteConfirmTitle'),
    message:
      activity.kind === 'message'
        ? t('messages.deleteConfirmMessage', {
            name: threadName(activity.thread)
          })
        : callRecordings
          ? t('calls.deleteConfirmWithRecordings', {
              name: callName(activity.call),
              count: callRecordings
            })
          : t('calls.deleteConfirmMessage', {
              name: callName(activity.call)
            }),
    confirmLabel: t('common.delete'),
    tone: 'danger'
  })
  if (!confirmed) return

  deletingActivityKey.value = activity.key
  activityMutationError.value = ''
  try {
    if (activity.kind === 'message') {
      await deleteMessageThread(activity.thread)
    } else {
      await deleteCall(activity.call)
      forgetCallRecordings(activity.call.id)
    }
    if (selectionKey.value === activity.key) {
      await router.replace({ name: 'dashboard' })
    }
  } catch (error) {
    activityMutationError.value =
      error instanceof Error
        ? error.message
        : activity.kind === 'message'
          ? t('messages.deleteFailed')
          : t('calls.deleteFailed')
  } finally {
    deletingActivityKey.value = ''
  }
}

async function batchSetRead(read: boolean): Promise<void> {
  const selected = batchActivities.value
  if (batchBusy.value || selected.length === 0) return
  const threads = batchMessageActivities.value.map(activity => activity.thread)
  const calls = batchMissedCallActivities.value.map(activity => activity.call)
  if (threads.length === 0 && calls.length === 0) return
  batchBusy.value = true
  activityMutationError.value = ''
  try {
    if (!read && selected.some(activity => activity.key === selectionKey.value)) {
      await router.replace({ name: 'dashboard' })
    }
    await Promise.all([
      read ? markThreadsRead(threads) : markThreadsUnread(threads),
      updateMissedCallsReadState(calls, read)
    ])
  } catch (error) {
    activityMutationError.value =
      error instanceof Error ? error.message : t('runtime.requestFailed')
  } finally {
    batchBusy.value = false
  }
}

async function batchSetFavorite(favorite: boolean): Promise<void> {
  if (batchBusy.value || batchActivities.value.length === 0) return
  batchBusy.value = true
  activityMutationError.value = ''
  try {
    await Promise.all([
      setThreadsFavorite(
        batchMessageActivities.value.map(activity => activity.thread),
        favorite
      ),
      setCallsFavorite(
        batchCallActivities.value.map(activity => activity.call),
        favorite
      )
    ])
  } catch (error) {
    activityMutationError.value =
      error instanceof Error ? error.message : t('common.favoriteFailed')
  } finally {
    batchBusy.value = false
  }
}

async function batchDelete(): Promise<void> {
  const selected = batchActivities.value
  if (batchBusy.value || selected.length === 0) return
  const calls = selected
    .filter(
      (activity): activity is Extract<CommunicationActivity, { kind: 'call' }> =>
        activity.kind === 'call'
    )
    .map(activity => activity.call)
  const threads = selected
    .filter(
      (activity): activity is Extract<CommunicationActivity, { kind: 'message' }> =>
        activity.kind === 'message'
    )
    .map(activity => activity.thread)
  const recordings = calls.reduce((total, call) => total + recordingCount(call), 0)
  const confirmed = await requestConfirmation({
    title: t('dashboard.deleteSelectedTitle'),
    message: recordings
      ? t('dashboard.deleteSelectedWithRecordings', {
          count: selected.length,
          recordings
        })
      : t('dashboard.deleteSelectedMessage', { count: selected.length }),
    confirmLabel: t('common.delete'),
    tone: 'danger'
  })
  if (!confirmed) return
  batchBusy.value = true
  activityMutationError.value = ''
  try {
    const deletedKeys = new Set(selected.map(activity => activity.key))
    await Promise.all([
      deleteMessageThreads(threads),
      deleteCalls(calls)
    ])
    for (const call of calls) forgetCallRecordings(call.id)
    if (deletedKeys.has(selectionKey.value)) {
      await router.replace({ name: 'dashboard' })
    }
    selection.exit()
  } catch (error) {
    activityMutationError.value =
      error instanceof Error ? error.message : t('runtime.requestFailed')
  } finally {
    batchBusy.value = false
  }
}

function onSelectionKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape' && selection.active.value) selection.exit()
}

function selectOverview(): void {
  composingMessage.value = false
  void router.push({ name: 'dashboard', query: { item: 'overview' } })
}

function selectActivity(activity: CommunicationActivity): void {
  composingMessage.value = false
  const from = selectionKey.value === 'activity' ? 'activity' : undefined
  void router.push({ name: 'dashboard', query: { item: activity.key, from } })
}

function backToList(): void {
  if (route.query.from === 'settings') {
    void router.push({ name: 'settings' })
    return
  }
  const query = route.query.from === 'activity' ? { item: 'activity' } : {}
  void router.push({ name: 'dashboard', query })
}

function callNumber(number: string, label = '', contextLineKey = ''): void {
  if (dialUnavailable.value) return
  openDialer(number, label, contextLineKey)
}

function startMessage(number: string, name = '', contextLineKey = ''): void {
  if (messageUnavailable.value) return
  messageComposeRecipient.value = number
  messageComposeRecipientName.value = name
  messageComposeLineKey.value = contextLineKey
  composingMessage.value = true
}

function deviceFor(line: LineSummary) {
  return devicesResource.data.find(device => device.imei === line.device_imei)
}

function openLineSettings(line: LineSummary): void {
  if (line.module_only) return
  if (line.id) selectDeviceConfiguration(line.id)
  void router.push({ path: '/devices', query: line.id ? { device: line.id } : {} })
}

function callContact(contact: Contact): void {
  const number = primaryPhoneDestination(contact.phones)
  if (number) callNumber(number, contact.display_name)
}

function messageContact(contact: Contact): void {
  const number = primaryPhoneDestination(contact.phones)
  if (number) startMessage(number, contact.display_name)
}

function composeMessage(): void {
  startMessage('')
}

function closeMessageComposer(): void {
  composingMessage.value = false
}

function finishMessageComposer(threadKey?: string): void {
  composingMessage.value = false
  void loadThreads(true)
  if (threadKey) {
    void router.replace({
      name: 'dashboard',
      query: { item: `message:${messageThreadReference(threadKey)}` }
    })
  }
}

function messageFromCall(request: {
  number: string
  name: string
  contextLineKey: string
}): void {
  startMessage(request.number, request.name, request.contextLineKey)
}

function createContact(): void {
  if (!contactEditingAvailable) return
  contactEditorError.value = ''
  contactEditorOpen.value = true
}

async function saveNewContact(input: ContactInput): Promise<void> {
  contactSaving.value = true
  contactEditorError.value = ''
  try {
    await saveContact(input)
    contactEditorOpen.value = false
    showSuccess(t('common.saved'))
  } catch (error) {
    contactEditorError.value =
      error instanceof Error ? error.message : t('contacts.saveFailed')
  } finally {
    contactSaving.value = false
  }
}

function retryActivities(): void {
  if (callsResource.status === 'error') void loadCalls(true)
  if (threadsResource.status === 'error') void loadThreads(true)
}

const routesChecked = ref(false)
const moduleRoutes = ref(readModuleRoutes(null))
const vitalsText = computed(() => vitalsWords(locale.value))
const recentFeed = useFeed(async signal => {
  const latest = mostRecent(await daily('activity',signal))
  return { latest, now_ms:Date.now(), next_ms:0 }
}, 120_000, {history:true,paused:()=>!showLanding.value})
const stamp = useStamp()
function recentLabel(id:string) {
  const zh = locale.value.startsWith('zh')
  const copy = dailyCopy(zh)
  if (recentFeed.error.value) return copy.missing
  if (!recentFeed.data.value) return '—'
  const last = recentFeed.data.value.latest.get(id)
  if (!last?.at) return copy.none
  const kind = last.kind === 'sms' ? copy.sms : copy.call
  return kind + ' · ' + stamp(last.at)
}
const moduleCards = computed(() =>
  moduleRows(presentModules.value, devicesResource.data, moduleRoutes.value, isAdmin.value).map(row => {
    const { changed, line, number, vitals } = row
    const unavailable = !!routeScope.value && line.iccid.startsWith('rsh:') && !vitals && !changed
    const zh = locale.value.startsWith('zh')
    const { unknown, unsupported, ready } = dailyCopy(zh)
    const registered = !changed && !unavailable && (vitals?.registered ?? isRegisteredNetwork(line))
    const bars = !registered ? null : vitals ? homeSignalBars(vitals.signal, vitals.rsrp) : homeSignalBars(line.signal_quality)
    const voice = changed || unavailable ? unknown : vitals ? homeVoice(vitals, locale.value)
      : line.capabilities?.voice === false ? unsupported
      : isVoiceServiceReady(line) && lineCanPlaceVoiceCall(line) ? ready : unknown
    return {
      ...row,
      voice, recent: changed ? '—' : recentLabel(line.id),
      label: changed ? vitalsText.value.swapped : lineDisplayLabel({ ...line, phone_number: number }),
      strength: bars == null ? null : vitals ? nodeSignal(vitals) :
        line.signal_quality != null ? line.signal_quality + '%' : null,
      registered, bars,
      alert: unavailable ? (routesChecked.value ? vitalsText.value.failed : vitalsText.value.wait) :
        vitals ? nodeWarnings({ ...vitals, alerts: vitals.alerts.filter(k =>
          k !== 'ims_pending' && k !== 'offline' && (k !== 'network' || registered)) }, locale.value) : ''
    }
  })
)
const routeScope = computed(() => {
  if (!showLanding.value || !isAdmin.value || fixtureMode) return ''
  return presentModules.value.filter(line => line.iccid.startsWith('rsh:'))
    .map(line => line.iccid).sort().join(',')
})

let routesRequest: AbortController | undefined
async function refreshModuleRoutes() {
  if (!routeScope.value || document.hidden || routesRequest) return
  const request = new AbortController()
  routesRequest = request
  try {
    const payload = await writeJSON('/api/v1/nodes/rustsimhub-transport', 'POST',
      { action: 'list' }, 200, request.signal)
    if (!request.signal.aborted) moduleRoutes.value = readModuleRoutes(payload)
  } catch {
    if (!request.signal.aborted) moduleRoutes.value = readModuleRoutes(null)
  } finally {
    if (routesRequest === request) {
      routesChecked.value = true
      routesRequest = undefined
    }
  }
}

watch(routeScope, (scope, _previous, onCleanup) => {
  if (!scope) return
  onCleanup(() => {
    routesChecked.value = false
    routesRequest?.abort()
    routesRequest = undefined
    moduleRoutes.value = readModuleRoutes(null)
  })
  void refreshModuleRoutes()
}, { immediate: true })

function refreshUsage() {
  void refreshModuleRoutes()
  if (!document.hidden && showLanding.value) void loadNetwork(true, true)
}
let usageTimer: number | undefined
function loadDashboard(): void {
  void waitForInitialLoad([
    () => loadBootstrap(),
    () => refreshCalls(),
    () => refreshThreads(),
    () => refreshContacts(),
    () => loadDevices(),
    () => refreshRecordingWorkspace(false),
    () => networkState.snapshot ? loadNetwork(true, true) : loadNetwork()
  ])
}

watch(activities, items => selection.reconcile(items))

// ONE poll of the node list feeds every Node group. It runs only while the
// overview (the pane the groups are in) is what the detail pane shows, and
// stops -- cancelling the request in flight -- when that changes or the page
// goes away.
let nodeFleetHeld = false
function holdNodeFleet(wanted: boolean): void {
  if (fixtureMode || wanted === nodeFleetHeld) return
  nodeFleetHeld = wanted
  if (wanted) acquireNodeFleet()
  else releaseNodeFleet()
}
const needsNodeFleet = computed(() => isAdmin.value && !showLanding.value && overviewSelected.value)
watch(needsNodeFleet, holdNodeFleet)
onMounted(() => { holdNodeFleet(needsNodeFleet.value) })
onBeforeUnmount(() => { holdNodeFleet(false) })

onMounted(() => {
  window.addEventListener('keydown', onSelectionKeydown)
  loadDashboard()
  usageTimer = window.setInterval(refreshUsage, 60000)
  document.addEventListener('visibilitychange',refreshUsage)
})

onBeforeUnmount(() => {
  window.clearInterval(usageTimer)
  document.removeEventListener('visibilitychange',refreshUsage)
  window.removeEventListener('keydown', onSelectionKeydown)
})
</script>

<template>
  <SkinHome
    v-if="showLanding && skin !== 'classic'"
    :skin="skin" :lines="moduleCards" :activities="activities" :threads="threadsResource.data"
    :figures="homeFigures" :errors="[...activityErrors, networkState.error].filter(Boolean)" :loading="activityLoading"
    :line-notice="bootstrapResource.error || (initialLoading ? t('dashboard.loadingLines') : t('dashboard.noLines'))"
    :message-unavailable="messageUnavailable" :dial-unavailable="dialUnavailable"
    @select="selectActivity" @compose="composeMessage" @call="callNumber"
  />
  <div v-else-if="showLanding" class="home-overview">
    <div class="home-overview__content">
      <header class="home-overview__heading">
        <h1>{{ t('dashboard.overview') }}</h1>
        <FollowupEntry />
        <RouterLink class="secondary-button" :to="{ name: 'dashboard', query: { item: 'activity' } }">
          {{ t('dashboard.activity') }}
        </RouterLink>
        <button type="button" class="primary-button" :disabled="Boolean(messageUnavailable)"
          :title="messageUnavailable || t('dashboard.newMessage')" @click="composeMessage">
          <MessageSquareText :size="17" />{{ t('dashboard.newMessage') }}
        </button>
      </header>
      <GatewayOverview :style="tileStyle('metrics')" />
      <nav :style="tileStyle('stats')" class="quick-stats"  :aria-label="t('workspaceRedesign.devicesAndServices')">
        <RouterLink to="/messages?filter=unread">
          <MessageSquareText /><div><span>{{ t('dashboard.unreadMessages') }}</span>
          <b>{{ threadsResource.status === 'ready' ? unreadMessages : '—' }}</b></div><ArrowUpRight />
        </RouterLink>
        <RouterLink to="/calls?filter=missed">
          <PhoneMissed /><div><span>{{ t('dashboard.missedCalls') }}</span>
          <b>{{ callsResource.status === 'ready' ? missedCalls : '—' }}</b></div><ArrowUpRight />
        </RouterLink>
        <RouterLink to="/devices">
          <RadioTower /><div><span>{{ t('dashboard.onlineModules') }}</span>
          <b>{{ bootstrapResource.status === 'ready' ? onlineModules : '—' }}<small v-if="bootstrapResource.status === 'ready'"> / {{ presentModules.length }}</small></b></div><ArrowUpRight />
        </RouterLink>
        <RouterLink to="/traffic" :title="networkState.error || t('dashboard.viewTraffic')">
          <ChartNoAxesCombined /><div><span>{{ t('dashboard.monthTraffic') }}</span>
          <b>{{ trafficSnapshot?.available && !networkState.error ? formatBytes(monthTraffic) : '—' }}</b></div><ArrowUpRight />
        </RouterLink>
      </nav>
      <p v-if="activityErrors.length || networkState.error" role="status" class="field-error">
        {{ [...activityErrors,networkState.error].filter(Boolean).join(' · ') }}
      </p>
      <div :style="tileStyle('details')" class="home-overview__grid">
        <section class="home-panel">
          <header>
            <h2>{{ t('workspaceRedesign.recentMessages') }}</h2>
            <RouterLink to="/messages">{{ t('shell.messages') }}<ChevronRight :size="16" /></RouterLink>
          </header>
          <p v-if="!recentMessages.length" class="home-panel__state">
            <Inbox :size="32" />
            {{ threadsResource.error || (activityLoading ? t('dashboard.loadingActivities') : t('dashboard.noActivities')) }}
          </p>
          <button v-for="activity in recentMessages" :key="activity.key" type="button" class="home-message" @click="selectActivity(activity)">
            <BaseAvatar :name="threadName(activity.thread)" :src="avatarForNumber(activity.thread.peer)" />
            <span><strong><i v-if="threadIsUnread(activity.thread)" class="new-dot" />{{ threadName(activity.thread) }}</strong><small>{{ activity.thread.last_content }}</small></span>
            <time :datetime="activity.timestamp">{{ formatRelativeDate(activity.timestamp) }}</time>
          </button>
          <footer>
            <RouterLink to="/communication/forwarding"><Send :size="15" />{{ t('homesim.forwarder.title') }}<ChevronRight :size="15" /></RouterLink>
          </footer>
        </section>
        <section class="home-panel">
          <header>
            <h2>{{ t('dashboard.moduleStatus') }}</h2>
            <RouterLink to="/devices">{{ t('dashboard.manageDevices') }}<ChevronRight :size="16" /></RouterLink>
          </header>
          <div v-if="presentModules.length" class="home-lines">
            <RouterLink v-for="{ line, number, ip, usb, label, registered, strength, bars, vitals, alert, voice, recent } in moduleCards" :key="lineKey(line)" class="home-line" :to="{ path: '/devices', query: line.id && !line.module_only ? { device: line.id } : {} }">
              <span class="sim-symbol" :class="{ registered }"><Smartphone :size="21" /></span>
              <span class="home-line__identity">
                <strong :title="label">{{ label }}</strong>
                <small class="home-line__contact">
                  <span v-if="!number">{{ t('calls.unknownNumber') }}</span>
                  <span v-if="isAdmin && (ip || line.iccid.startsWith('rsh:'))"><b>{{ usb ? 'USB' : 'IP' }}</b><bdi dir="ltr">{{ ip || '—' }}</bdi></span>
                  <span :title="vitals?.registered ? imsText(vitals.ims, locale) : undefined">{{ voice }}</span>
                  <span v-if="vitals?.temperature != null" :title="vitalsText.temperature">{{ vitals.temperature.toFixed(1) }} °C</span>
                  <span v-if="vitals?.online != null">{{ vitalsText.online }} {{ elapsed(vitals.online, locale) }}</span>
                </small>
                <small class="recent-line"><History :size="13"/>{{ recent }}</small>
                <small v-if="alert" class="node-warning">{{ alert }}</small>
              </span>
              <span class="signal">
                <b v-if="registered">{{ accessTechnologyLabel(line.serving_radio?.access_technology) }}</b>
                <HomeSignal :bars="bars" :reading="strength" />
              </span>
            </RouterLink>
          </div>
          <p v-else class="home-panel__state"><RadioTower :size="32" />
            {{ bootstrapResource.error || (initialLoading ? t('dashboard.loadingLines') : t('dashboard.noLines')) }}
          </p>
          <dl class="home-facts">
            <div><dt>{{ t('dashboard.callReady') }}</dt><dd>{{ bootstrapResource.status === 'ready' ? callReadyLines : '—' }}</dd></div>
            <div><dt>{{ t('dashboard.messageReady') }}</dt><dd>{{ bootstrapResource.status === 'ready' ? messageReadyLines : '—' }}</dd></div>
            <div><dt>{{ t('traffic.todayTraffic') }}</dt><dd>{{ trafficSnapshot?.available && !networkState.error ? formatBytes(todayTraffic) : '—' }}</dd></div>
          </dl>
          <footer>
            <RouterLink to="/?item=overview">{{ t('dashboard.overview') }}<ChevronRight :size="15" /></RouterLink>
          </footer>
        </section>
      </div>
    </div>
  </div>

  <WorkspaceMasterDetail
    v-else
    class="dashboard-workspace"
    :has-selection="hasSelection"
    :batch-selecting="selecting"
    list-class="dashboard-activity-pane"
  >
    <template #list>
      <WorkspaceListHeader
        :title="t('dashboard.activity')"
        :count="activityLoading ? undefined : activities.length"
        compact-mode="hidden"
      >
        <template #actions>
          <ListSelectionToggle
            :active="selecting"
            :label="t('common.selectMultiple')"
            :done-label="t('common.done')"
            :disabled="activities.length === 0"
            @toggle="selection.toggleMode"
          />
          <button
            class="icon-button dashboard-activity-action"
            type="button"
            :disabled="Boolean(messageUnavailable)"
            :title="messageUnavailable || t('dashboard.newMessage')"
            :aria-label="t('dashboard.newMessage')"
            @click="composeMessage"
          >
            <MessageSquareText :size="19" />
          </button>
          <button
            v-if="contactEditingAvailable"
            class="icon-button dashboard-activity-action"
            type="button"
            :title="t('contacts.new')"
            :aria-label="t('contacts.new')"
            @click="createContact"
          >
            <UserPlus :size="19" />
          </button>
        </template>
      </WorkspaceListHeader>

      <button
        class="list-item dashboard-overview-row"
        :class="{ 'is-selected': overviewSelected }"
        type="button"
        @click="selectOverview"
      >
        <span class="dashboard-activity-icon"><House :size="18" /></span>
        <span class="list-item__content">
          <strong>{{ t('dashboard.overview') }}</strong>
          <small>
            {{
              t('dashboard.modulesOnline', {
                online: onlineModules,
                total: presentModules.length
              })
            }}
          </small>
        </span>
        <ChevronRight :size="16" />
      </button>

      <div class="dashboard-list-label">{{ t('dashboard.recentActivity') }}</div>

      <LoadingSkeletonBoundary :loading="activityLoading">
        <template #skeleton>
          <ListSkeleton :label="t('dashboard.loadingActivities')" />
        </template>
        <StatePanel
          v-if="activities.length === 0 && activityErrors.length > 0"
          :state="activityRetryable ? 'error' : 'forbidden'"
          :title="t('dashboard.loadActivitiesFailed')"
          :detail="activityErrors.join('；')"
          :retryable="activityRetryable"
          @retry="retryActivities"
        />
        <StatePanel
          v-else-if="activities.length === 0"
          state="empty"
          :title="t('dashboard.noActivities')"
        />
        <div v-else class="item-list dashboard-activity-list">
        <div v-if="activityMutationError" class="dashboard-inline-error" role="alert">
          <AlertCircle :size="15" />
          <span>{{ activityMutationError }}</span>
        </div>
        <div v-if="activityErrors.length > 0" class="dashboard-inline-error" role="alert">
          <AlertCircle :size="15" />
          <span>{{ activityErrors.join('；') }}</span>
          <button class="text-button" v-if="activityRetryable" type="button" @click="retryActivities">
            {{ t('common.retry') }}
          </button>
        </div>
        <SelectableListRow
          v-for="activity in activities"
          :key="activity.key"
          :active="selecting"
          :selected="selection.has(activity)"
          :arriving="activityIsArriving(activity)"
          :label="
            t('common.selectItem', {
              name:
                activity.kind === 'message'
                  ? threadName(activity.thread)
                  : callName(activity.call)
            })
          "
          @toggle="selection.toggle(activity)"
        >
          <SwipeActionRow
            :can-read="activityHasReadState(activity)"
            :read-mode="activityIsUnread(activity) ? 'read' : 'unread'"
            :read-label="
              activityIsUnread(activity)
                ? t('common.markRead')
                : t('common.markUnread')
            "
            :delete-label="t('common.delete')"
            :disabled="selecting || Boolean(deletingActivityKey)"
            @read="toggleActivityRead(activity)"
            @delete="removeActivity(activity)"
          >
            <MessageThreadListItem
              v-if="activity.kind === 'message'"
              :thread="activity.thread"
              :name="threadName(activity.thread)"
              :peer="displayPhoneNumber(activity.thread.peer, activity.thread.line_id)"
              :avatar="avatarForNumber(activity.thread.peer)"
              :contact-bound="Boolean(
                activity.thread.contact_id || contactForNumber(activity.thread.peer)
              )"
              :line="lineTagLine(lineForThread(activity.thread), activity.thread.line_id)"
              :line-fallback="threadLineFallback(activity.thread)"
              :selected="selectionKey === activity.key"
              :favorite-interactive="false"
              @select="selectActivity(activity)"
            />
            <CallHistoryListItem
              v-else
              :call="activity.call"
              :name="callName(activity.call)"
              :number="displayPhoneNumber(activity.call.remote_number, activity.call.line_id)"
              :avatar="avatarForNumber(activity.call.remote_number)"
              :contact-bound="Boolean(
                activity.call.contact_id ||
                  contactForNumber(activity.call.remote_number)
              )"
              :line="lineTagLine(lineForCall(activity.call), activity.call.line_id)"
              :line-fallback="callLineFallback(activity.call)"
              :selected="selectionKey === activity.key"
              :has-recording="hasPlayableRecording(activity.call)"
              @select="selectActivity(activity)"
            />
          </SwipeActionRow>
        </SelectableListRow>
        </div>
      </LoadingSkeletonBoundary>
      <BatchActionBar
        v-if="selecting"
        :selected="selectionCount"
        :total="activities.length"
        :selected-label="t('common.selectedCount', { count: selectionCount })"
        :select-all-label="t('common.selectAll')"
        :clear-all-label="t('common.clearAll')"
        :done-label="t('common.done')"
        :busy="batchBusy"
        @select-all="selection.selectAll(activities)"
        @done="selection.exit"
      >
        <button
          v-if="batchHasReadState"
          type="button"
          :disabled="batchBusy"
          :title="batchHasUnread ? t('common.markRead') : t('common.markUnread')"
          @click="batchSetRead(batchHasUnread)"
        >
          <MailOpen v-if="batchHasUnread" :size="17" />
          <Mail v-else :size="17" />
          <span>
            {{ batchHasUnread ? t('common.markRead') : t('common.markUnread') }}
          </span>
        </button>
        <button
          v-if="batchActivities.length > 0"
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
          v-if="batchActivities.length > 0"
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
      <article
        v-if="initialLoading || skeletonPreviewEnabled"
        class="detail-pane dashboard-detail-pane"
      >
        <LoadingSkeletonBoundary :loading="initialLoading">
          <template #skeleton>
            <WorkspaceDetailSkeleton
              :label="t('dashboard.loadingActivityDetail')"
              shape="dashboard"
            />
          </template>
        </LoadingSkeletonBoundary>
      </article>

      <template v-else>
        <MessagesView
          v-if="composingMessage"
          embedded-compose
          :initial-recipient="messageComposeRecipient"
          :initial-recipient-name="messageComposeRecipientName"
          :context-line-key="messageComposeLineKey"
          @close="closeMessageComposer"
          @sent="finishMessageComposer"
        />

        <MessagesView
          v-else-if="selectedThread"
          :embedded-thread-key="selectedThread.key"
          @close="backToList"
        />

        <CallsView
          v-else-if="selectedCall"
          :embedded-call-id="selectedCall.id"
          @close="backToList"
          @message="messageFromCall"
        />

        <article v-else class="detail-pane dashboard-detail-pane">
          <template v-if="overviewSelected">
            <div class="dashboard-detail-scroll">
          <header class="dashboard-overview-heading">
            <RadioTower :size="24" aria-hidden="true" />
            <h1>{{ t('dashboard.communicationSummary') }}</h1>
          </header>
          <button
            class="icon-button mobile-back dashboard-overview-back"
            :class="{ 'is-shell-managed': route.query.from === 'settings' }"
            type="button"
            :title="backLabel"
            :aria-label="backLabel"
            @click="backToList"
          >
            <ArrowLeft :size="20" />
          </button>
          <section
            class="dashboard-summary-grid"
            :aria-label="t('dashboard.communicationSummary')"
          >
            <RouterLink
              class="dashboard-summary-card is-message"
              :to="{ name: 'messages', query: { filter: 'unread' } }"
            >
              <span class="dashboard-summary-icon">
                <MessageSquareText :size="20" />
              </span>
              <span class="dashboard-summary-value">{{ unreadMessages }}</span>
              <span class="dashboard-summary-label">
                {{ t('dashboard.unreadMessages') }}
              </span>
              <ChevronRight :size="17" />
            </RouterLink>
            <RouterLink
              class="dashboard-summary-card is-missed"
              :to="{ name: 'calls', query: { filter: 'missed' } }"
            >
              <span class="dashboard-summary-icon">
                <PhoneMissed :size="20" />
              </span>
              <span class="dashboard-summary-value">{{ missedCalls }}</span>
              <span class="dashboard-summary-label">
                {{ t('dashboard.missedCalls') }}
              </span>
              <ChevronRight :size="17" />
            </RouterLink>
            <RouterLink
              class="dashboard-summary-card is-lines"
              :to="{ name: 'settings', params: { section: 'devices' } }"
            >
              <span class="dashboard-summary-icon">
                <RadioTower :size="20" />
              </span>
              <span class="dashboard-summary-value">
                {{ onlineModules }}<small>/{{ presentModules.length }}</small>
              </span>
              <span class="dashboard-summary-label">
                {{ t('dashboard.onlineModules') }}
              </span>
              <ChevronRight :size="17" />
            </RouterLink>
            <RouterLink class="dashboard-summary-card is-traffic" :to="{ name: 'traffic' }">
              <span class="dashboard-summary-icon">
                <ChartNoAxesCombined :size="20" />
              </span>
              <span class="dashboard-summary-value">{{ formatBytes(monthTraffic) }}</span>
              <span class="dashboard-summary-label">
                {{ t('dashboard.monthTraffic') }}
              </span>
              <ChevronRight :size="17" />
            </RouterLink>
          </section>

          <section class="dashboard-detail-section" aria-labelledby="dashboard-contacts-title">
            <header>
              <div>
                <h3 id="dashboard-contacts-title">
                  {{ t('dashboard.favoriteContacts') }}
                </h3>
              </div>
              <RouterLink :to="{ name: 'contacts' }">
                {{ t('dashboard.allContacts') }}
                <ChevronRight :size="15" />
              </RouterLink>
            </header>
            <LoadingSkeletonBoundary
              :loading="contactsResource.status === 'loading' || contactsResource.status === 'idle'"
            >
              <template #skeleton>
                <SectionSkeleton
                  :label="t('contacts.loading')"
                  variant="rows"
                  :rows="3"
                />
              </template>
              <div
                v-if="contactsResource.status === 'error' || contactsResource.status === 'forbidden'"
                class="dashboard-section-state dashboard-section-state--error"
                role="alert"
              >
              <AlertCircle :size="17" />
              <span>{{ contactsResource.error || t('contacts.loadFailed') }}</span>
              <button class="text-button"
                v-if="contactsResource.status === 'error'"
                type="button"
                @click="loadContacts(true)"
              >
                {{ t('common.retry') }}
              </button>
              </div>
              <div
                v-else-if="favoriteContacts.length === 0"
                class="dashboard-section-state dashboard-favorites-empty"
              >
              <Star :size="17" />
              {{ t('dashboard.noFavoriteContacts') }}
              </div>
              <div v-else class="dashboard-detail-list">
              <div
                v-for="contact in favoriteContacts"
                :key="contact.id"
                class="dashboard-contact-row"
              >
                <RouterLink :to="{ name: 'contacts', params: { contactId: contact.id } }">
                  <BaseAvatar
                    class="dashboard-favorite-avatar"
                    :name="contact.display_name"
                    :src="contact.avatar"
                  />
                  <span class="dashboard-contact-identity">
                    <strong>{{ contact.display_name }}</strong>
                    <small>
                      {{ primaryPhone(contact.phones) || t('contacts.noNumber') }}
                    </small>
                  </span>
                </RouterLink>
                <span class="dashboard-contact-actions">
                  <button
                    class="icon-button"
                    type="button"
                    :disabled="!primaryPhone(contact.phones) || Boolean(dialUnavailable)"
                    :title="dialUnavailable || t('dashboard.dial')"
                    :aria-label="t('dashboard.callContact', { name: contact.display_name })"
                    @click="callContact(contact)"
                  >
                    <Phone :size="17" />
                  </button>
                  <button
                    class="icon-button"
                    type="button"
                    :disabled="!primaryPhone(contact.phones) || Boolean(messageUnavailable)"
                    :title="messageUnavailable || t('dashboard.message')"
                    :aria-label="t('dashboard.messageContact', { name: contact.display_name })"
                    @click="messageContact(contact)"
                  >
                    <MessageSquareText :size="17" />
                  </button>
                </span>
              </div>
              </div>
            </LoadingSkeletonBoundary>
          </section>

          <section class="dashboard-detail-section" aria-labelledby="dashboard-traffic-title">
            <header>
              <div>
                <h3 id="dashboard-traffic-title">{{ t('shell.traffic') }}</h3>
              </div>
              <RouterLink :to="{ name: 'traffic' }">
                {{ t('dashboard.viewTraffic') }}
                <ChevronRight :size="15" />
              </RouterLink>
            </header>
            <LoadingSkeletonBoundary
              :loading="networkState.status === 'loading' || networkState.status === 'idle'"
            >
              <template #skeleton>
                <SectionSkeleton
                  :label="t('dashboard.loadingTraffic')"
                  variant="facts"
                  :rows="4"
                />
              </template>
              <div
                v-if="networkState.status === 'error' || networkState.status === 'forbidden'"
                class="dashboard-section-state dashboard-section-state--error"
                role="alert"
              >
              <AlertCircle :size="17" />
              <span>{{ networkState.error || t('dashboard.loadTrafficFailed') }}</span>
              <button class="text-button"
                v-if="networkState.status === 'error'"
                type="button"
                @click="loadNetwork(true)"
              >
                {{ t('common.retry') }}
              </button>
              </div>
              <div
                v-else-if="!trafficSnapshot?.available"
                class="dashboard-section-state"
              >
              <ChartNoAxesCombined :size="17" />
              {{ t('dashboard.trafficUnavailable') }}
              </div>
              <TrafficSummary
                v-else
                :today-bytes="todayTraffic"
                :month-bytes="monthTraffic"
                :connected-lines="connectedNetworkLines"
                :total-lines="trafficSnapshot.lines.length"
                :running-proxies="runningProxies"
                :total-proxies="trafficSnapshot.proxies.length"
              />
            </LoadingSkeletonBoundary>
          </section>

          <section class="dashboard-detail-section" aria-labelledby="dashboard-lines-title">
            <header>
              <div>
                <h3 id="dashboard-lines-title">{{ t('dashboard.moduleStatus') }}</h3>
                <span class="dashboard-section-metrics">
                  <span><b>{{ presentModules.length }}</b> {{ t('device.modules') }}</span>
                  <span><b>{{ onlineModules }}</b> {{ t('dashboard.online') }}</span>
                  <span><b>{{ callReadyLines }}</b> {{ t('dashboard.callReady') }}</span>
                  <span><b>{{ messageReadyLines }}</b> {{ t('dashboard.messageReady') }}</span>
                </span>
              </div>
              <RouterLink :to="{ name: 'settings', params: { section: 'devices' } }">
                {{ t('dashboard.manageDevices') }}
                <ChevronRight :size="15" />
              </RouterLink>
            </header>
            <LoadingSkeletonBoundary
              :loading="bootstrapResource.status === 'loading' || bootstrapResource.status === 'idle'"
            >
              <template #skeleton>
                <SectionSkeleton
                  :label="t('dashboard.loadingLines')"
                  variant="cards"
                  :rows="3"
                />
              </template>
              <div
                v-if="bootstrapResource.status === 'error' || bootstrapResource.status === 'forbidden'"
                class="dashboard-section-state dashboard-section-state--error"
                role="alert"
              >
              <AlertCircle :size="17" />
              <span>{{ bootstrapResource.error || t('dashboard.loadLinesFailed') }}</span>
              <button class="text-button"
                v-if="bootstrapResource.status === 'error'"
                type="button"
                @click="loadBootstrap(true)"
              >
                {{ t('common.retry') }}
              </button>
              </div>
              <div v-else-if="deviceGroups.length === 0" class="dashboard-section-state">
                <Inbox :size="17" />
                {{ t('dashboard.noLines') }}
              </div>
              <template v-else>
                <!-- ONE template for every device: a modem on the NAS and a
                     NasSimHub Node are drawn by the same two components, each
                     handed that device's own line and metrics. A device that
                     goes away leaves the list, and its whole group with it. -->
                <section
                  v-for="group in deviceGroups"
                  :key="group.device.key"
                  class="dashboard-device-group"
                  :class="{ 'dashboard-device-group--node': group.device.kind === 'node' }"
                >
                  <header class="dashboard-device-group__head">
                    <h3>{{ group.title }}</h3>
                    <span>{{ group.tag }}</span>
                  </header>
                  <SystemMetricsStrip :source="group.source" />
                  <DeviceCardGrid
                    :device="group.device"
                    :source="group.source"
                    :record="deviceFor(group.device.line)"
                    :runtime="networkRuntime(group.device.line)"
                    :default-line="lineKey(group.device.line) === defaultLineID"
                    :admin="isAdmin"
                    @select="openLineSettings(group.device.line)"
                  />
                </section>
              </template>
              <!-- What belongs to the NAS rather than to any one device, drawn
                   once whatever the number of devices above. -->
              <section v-if="isAdmin" class="dashboard-device-group dashboard-device-group--global">
                <header class="dashboard-device-group__head"><h3>{{ deviceGroupCopy.globalTitle }}</h3><span>{{ deviceGroupCopy.globalTag }}</span></header>
                <div class="dashboard-module-grid dashboard-module-grid--tall">
                  <NetworkGlobeCard />
                  <DHTMeshCard />
                  <WireGuardTrafficCard v-if="wireGuardUnlockState.unlocked" />
                  <ModuleSecurityCard />
                  <SoftwareUpdateCard />
                </div>
              </section>
            </LoadingSkeletonBoundary>
          </section>
            </div>
          </template>

          <WorkspaceDetailSkeleton
            v-else-if="activityLoading"
            :label="t('dashboard.loadingActivityDetail')"
            shape="communication"
          />
          <StatePanel
            v-else
            state="empty"
            :title="t('dashboard.activityMissing')"
            :detail="t('dashboard.activityMissingDetail')"
          />
        </article>
      </template>
    </template>
  </WorkspaceMasterDetail>

  <ContactEditor
    :open="contactEditorOpen"
    :lines="contactLines"
    :default-line-id="defaultLineID"
    :saving="contactSaving"
    :error="contactEditorError"
    @close="contactEditorOpen = false"
    @save="saveNewContact"
  />
</template>

<style scoped>
.home-overview {
  height:100%;overflow-y:auto;padding:clamp(14px,2.1vw,34px);
  --purple:#ac9bff;font-variant-numeric:tabular-nums;
}
:global(html[data-theme="light"] .home-overview) {--purple:#7453dd}
.home-overview__content {display:grid;grid-template-columns:minmax(0,1fr);gap:16px;max-width:1480px;margin-inline:auto;container:dashboard / inline-size}
.home-overview__heading,.home-panel header,.home-panel footer,.home-panel header a,.home-panel footer a {display:flex;align-items:center;gap:10px;flex-wrap:wrap}
.home-overview__heading {padding-bottom:4px}
.home-overview__heading h1 {margin-right:auto;font-size:26px;letter-spacing:-.02em}
.home-overview__heading button,.home-overview__heading a {min-height:38px;padding-inline:15px;font-size:13px}
.quick-stats {display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:16px}
.quick-stats a,.home-panel {min-width:0;border:1px solid var(--border);border-radius:var(--radius-surface);background:var(--surface);box-shadow:var(--panel-highlight)}
.quick-stats a {--tone:var(--accent);display:flex;align-items:center;gap:14px;padding:18px;position:relative;transition:border-color .2s,background .2s}
.quick-stats a:nth-child(2) {--tone:var(--danger)}
.quick-stats a:nth-child(3) {--tone:var(--success)}
.quick-stats a:nth-child(4) {--tone:var(--purple)}
.quick-stats a:hover {border-color:var(--tone);background:var(--surface-subtle)}
.quick-stats svg:first-child,.sim-symbol {width:42px;height:42px;padding:10px;flex:none;color:var(--tone);border-radius:13px;background:color-mix(in srgb,var(--tone) 12%,transparent)}
.quick-stats svg:last-child {width:16px;position:absolute;top:11px;right:12px;color:var(--faint)}
.quick-stats span,.home-facts dt {color:var(--muted);font-size:13px}
.quick-stats b {display:block;font-size:clamp(20px,2cqw,26px);font-weight:620;line-height:1.2;overflow-wrap:anywhere;margin-top:4px}
.quick-stats small {font-size:16px;color:var(--muted);font-weight:500}
.home-overview__grid {display:grid;grid-template-columns:minmax(0,1.13fr) minmax(0,1fr);gap:16px}
.home-panel {display:flex;flex-direction:column;padding:0 21px}
.home-panel header {justify-content:space-between;padding-block:18px 12px}
.home-panel h2 {font-size:16px;font-weight:650}
.home-panel header a,.home-panel footer a {gap:3px;color:var(--accent-strong);font-size:13px;min-height:28px}
.home-panel footer {margin-top:auto;border-top:1px solid var(--border);padding-block:10px;justify-content:flex-end}
.home-panel footer a {gap:7px;color:var(--muted-strong)}
.home-panel footer a:hover,.home-panel header a:hover {color:var(--accent)}
.home-panel__state {margin:auto;display:grid;gap:12px;text-align:center;justify-items:center;padding:40px 0;color:var(--muted);font-size:14px}
.home-message,.home-line {display:grid;grid-template-columns:auto minmax(0,1fr) auto;gap:12px;align-items:center;min-height:66px;text-align:left;color:var(--text);background:none;padding:9px 0}
.home-message+.home-message,.home-line+.home-line {border-top:1px solid var(--border)}
.home-message:hover,.home-line:hover {background:var(--surface-subtle)}
.home-panel :is(strong,small) {display:block;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.home-panel strong {font-size:14px;font-weight:600}
.home-panel :is(small,time) {margin-top:4px;color:var(--muted);font-size:12px}
.home-message time {align-self:start}
.new-dot {display:inline-block;background:var(--danger);border-radius:50%;width:7px;height:7px;vertical-align:2px;margin-right:7px}
.home-lines {max-height:416px;overflow:auto}
.home-line__identity .node-warning {color:var(--warning);white-space:normal;overflow-wrap:anywhere}
.home-line__identity {min-width:0}
.home-line__identity strong,.home-line__identity .home-line__contact {white-space:normal;overflow:visible;overflow-wrap:anywhere}
.home-line__identity .home-line__contact {display:flex;flex-wrap:wrap;gap:4px 14px;font-size:13px;font-variant-numeric:tabular-nums;color:var(--muted-strong)}
.home-line__contact span {display:inline-flex;align-items:center;gap:5px;min-width:0}
.home-line__contact :is(svg,b) {color:var(--accent-strong);flex:none}
.home-line__contact b {font-size:11px;font-weight:650}
.home-line .signal {max-width:7em;overflow-wrap:anywhere}
.home-panel .recent-line {display:flex;align-items:center;gap:6px;color:var(--muted-strong);font-variant-numeric:tabular-nums;white-space:normal}
@container dashboard (max-width: 480px) {
  .home-lines {max-height:none}
  .home-line {gap:8px}
  .home-line .signal {max-width:7em}
}
.sim-symbol {--tone:var(--muted);display:grid;place-items:center}
.sim-symbol.registered {--tone:var(--success)}
.signal {display:grid;justify-items:end;text-align:right;font-size:13px}
.signal b {font-weight:600;color:var(--accent-strong)}
.home-facts {display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:8px;margin:14px 0 20px;padding:14px;border-radius:12px;background:var(--surface-subtle)}
.home-facts dd {margin:5px 0 0;font-size:17px;font-weight:600}
@container dashboard (max-width: 1000px) {
  .quick-stats a {padding:14px;gap:10px}
  .quick-stats svg:last-child {display:none}
}
@container dashboard (max-width: 890px) {
  .home-overview__grid {grid-template-columns:minmax(0,1fr)}
}
@container dashboard (max-width: 720px) {
  .quick-stats {grid-template-columns:repeat(2,minmax(0,1fr));gap:10px}
  .quick-stats a {padding:12px 10px;gap:9px}
  .quick-stats svg:first-child {width:34px;height:34px;padding:8px;border-radius:10px}
  .quick-stats b {font-size:18px}
  .quick-stats span {font-size:12px}
  .home-panel {padding-inline:15px}
  .home-overview__heading h1 {font-size:18px}
  .home-overview__heading button,.home-overview__heading a {padding-inline:11px}
}
@container dashboard (max-width: 340px) {
  .quick-stats svg:first-child {display:none}
  .home-overview__heading h1 {font-size:16px}
  .home-facts {padding:10px}
  .home-facts dt {font-size:11px}
  .home-facts dd {font-size:14px}
}
.dashboard-device-group { margin-top: 20px; padding: 20px; border: 1px solid var(--border); border-radius: 18px; background: color-mix(in srgb, var(--surface-subtle) 50%, transparent); }
.dashboard-device-group__head { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 12px; margin-bottom: 18px; }
.dashboard-device-group__head h3 { margin: 0; font-size: 17px; color: var(--text); }
.dashboard-device-group__head > span { color: var(--muted); font: 12px ui-monospace, monospace; overflow-wrap: anywhere; }

.dashboard-device-group--node { border-color: color-mix(in srgb, var(--accent) 28%, var(--border)); }
@media(max-width: 860px) { .dashboard-device-group { padding: 14px; } }
.dashboard-metrics-source { margin: 0; color: var(--muted); font-size: 12px; }
.dashboard-workspace {
  grid-template-columns: minmax(300px, 344px) minmax(0, 1fr);
}

.dashboard-activity-pane {
  background: var(--surface);
}

.dashboard-overview-row {
  min-height: 70px;
  padding-inline: 16px;
}

.dashboard-list-label {
  min-height: 40px;
  padding: 13px 16px 9px;
  color: var(--muted);
  font-size: 12px;
  text-transform: none;
}

.dashboard-overview-row .list-item__content small {
  font-size: 12px;
}

.dashboard-inline-error {
  min-height: 48px;
  padding: 9px 14px;
  font-size: 12px;
}

.dashboard-detail-scroll {
  padding: 20px 24px 28px;
  container-type: inline-size;
}

.dashboard-overview-back {
  margin-bottom: 12px;
}

.dashboard-summary-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}

.dashboard-summary-card {
  display: grid;
  min-width: 0;
  min-height: 106px;
  align-items: center;
  grid-template-columns: 40px minmax(0, 1fr) auto;
  grid-template-rows: auto auto;
  column-gap: 12px;
  padding: 16px;
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  transition:
    border-color var(--motion-base) var(--ease-standard),
    background var(--motion-base) var(--ease-standard);
}

.dashboard-summary-card:hover {
  background: var(--surface-hover);
  border-color: var(--border-strong);
}

.dashboard-summary-icon {
  display: inline-grid;
  width: 40px;
  height: 40px;
  grid-row: 1 / 3;
  place-items: center;
  color: var(--blue);
  background: var(--blue-soft);
  border-radius: var(--radius-sm);
}

.dashboard-summary-card.is-missed .dashboard-summary-icon {
  color: var(--danger);
  background: var(--danger-soft);
}

.dashboard-summary-card.is-lines .dashboard-summary-icon {
  color: var(--accent-strong);
  background: var(--accent-soft);
}

.dashboard-summary-card.is-traffic .dashboard-summary-icon {
  color: var(--warning-strong);
  background: var(--warning-soft);
}

.dashboard-summary-value {
  align-self: end;
  overflow: hidden;
  font-size: 26px;
  font-variant-numeric: tabular-nums;
  font-weight: 700;
  line-height: 1;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dashboard-summary-value small {
  color: var(--muted);
  font-size: 15px;
  font-weight: 600;
}

.dashboard-summary-label {
  align-self: start;
  color: var(--muted);
  font-size: 13px;
}

.dashboard-summary-card > svg {
  grid-column: 3;
  grid-row: 1 / 3;
  color: var(--faint);
}

.dashboard-detail-section {
  margin-top: 24px;
  background: transparent;
  border: 0;
}

.dashboard-detail-section > header {
  min-height: 52px;
  padding: 0 0 12px;
  border-bottom: 0;
}

.dashboard-detail-section > header > div {
  display: flex;
  min-width: 0;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 8px 18px;
}

.dashboard-detail-section h3 {
  font-size: 16px;
}

.dashboard-section-metrics {
  display: inline-flex;
  flex-wrap: wrap;
  gap: 12px;
  color: var(--muted);
  font-size: 12px;
}

.dashboard-section-metrics b {
  color: var(--text);
  font-variant-numeric: tabular-nums;
}

.dashboard-detail-section > header a {
  min-height: 36px;
  font-size: 13px;
  white-space: nowrap;
}

/* auto-fill counts tracks using the MAXIMUM of a definite minmax, so
   minmax(320px, 420px) asks "how many 420s fit" and answers 1 for any width
   from 420 to 851 -- one column, and up to 431px of dead space beside it. A
   1fr maximum asks "how many 320s fit" instead and then shares the row out
   between them, so a 684px column area holds two 336px cards rather than one
   420px card and a void. The min() guards the other end: below 320px of
   available width a bare 320px minimum overflows the container.

   This is the same track the device settings panel has always used. The
   dashboard was the outlier. */
.dashboard-detail-list {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(320px, 100%), 1fr));
  justify-content: start;
  gap: 12px;
}

/* The card field's own track, and the reason it is a token rather than a
   value: the metrics strip above these cards is the same field of cards and
   has to land on the same vertical lines. It used to declare `repeat(4, 1fr)`
   of its own, so the two bands only agreed by accident -- measured on the
   operator's 3441px screen, the strip drew 4 columns of 622px over exactly the
   width the grid below split into 7 of 350px, and only the leftmost edge lined
   up. One definition, read by both, is the only way that cannot drift.

   360px rather than the 320px above: at 400px the field collapses to a single
   784px-wide card at 1280 and 1700 of window, which is worse than the problem
   being fixed. 360 holds 2 to 6 columns across 1024-3441 and never collapses.
   Measured at nine widths. */
.dashboard-module-grid {
  display: grid;
  grid-template-columns: var(--dashboard-card-track);
  justify-content: start;
  gap: 12px;
}

/* Cards in a row share a height, so their bottom edges line up. This is only
   safe because the grids above hold one height class each: stretching a 300px
   card to match a 560px one is what left the voids this used to avoid by
   giving up on alignment altogether. */
.dashboard-module-grid {
  align-items: stretch;
}

/* The second grid follows the first with the same gap between them as between
   the cards, so the two read as one field of cards rather than two sections. */
.dashboard-module-grid--tall {
  margin-top: 12px;
}


.dashboard-module-grid > :deep(.module-card),
.dashboard-detail-list > .dashboard-contact-row {
  width: 100%;
  max-width: 420px;
}

/* Cards fill their track. The 420px cap each of these carries is right when
   the card stands on its own, but the track is already sized to fit the row,
   so inside this grid a cap only leaves a hole to the right of a lone card --
   which is what a single-column layout looked like at 1024 and 1440. */
.dashboard-module-grid > :deep(.module-card),
.dashboard-module-grid :deep(.insight-card),
.dashboard-module-grid > :deep(.globe-card),
.dashboard-module-grid > :deep(.mesh-card),
.dashboard-module-grid > :deep(.modsec-card),
.dashboard-module-grid > :deep(.update-card) {
  max-width: none;
}

.dashboard-detail-list {
  gap: 10px;
}

.dashboard-contact-row {
  min-height: 72px;
  padding: 10px 12px;
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
}

.dashboard-contact-row:last-child {
  border-bottom: 1px solid var(--border);
}

.dashboard-contact-row > a > :deep(.dashboard-favorite-avatar) {
  display: inline-grid;
  min-width: 0;
  place-items: center;
  flex-direction: initial;
  gap: 0;
}

.dashboard-contact-row strong {
  font-size: 14px;
}

.dashboard-contact-row small {
  font-size: 12px;
}

.dashboard-contact-actions {
  gap: 4px;
}

.dashboard-contact-actions .icon-button {
  width: 38px;
  height: 38px;
  flex-basis: 38px;
}

.dashboard-section-state {
  min-height: 92px;
  padding: 18px;
  font-size: 13px;
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
}

.dashboard-favorites-empty {
  min-height: 72px;
}

@container (max-width: 920px) {
  .dashboard-summary-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 1100px) {
  .dashboard-summary-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 860px) {
  .dashboard-workspace {
    grid-template-columns: minmax(0, 1fr);
  }

  .dashboard-overview-row,
  .dashboard-list-label {
    display: none;
  }

  .dashboard-workspace > :deep(.workspace) {
    grid-area: 1 / 1;
    min-width: 0;
    min-height: 0;
  }

  .dashboard-detail-scroll {
    padding: 16px 16px 24px;
  }

  .dashboard-summary-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 8px;
  }

  .dashboard-summary-card {
    min-height: 92px;
    grid-template-columns: 34px minmax(0, 1fr);
    column-gap: 9px;
    padding: 12px;
  }

  .dashboard-summary-icon {
    width: 34px;
    height: 34px;
  }

  .dashboard-summary-card > svg {
    display: none;
  }

  .dashboard-summary-value {
    font-size: 22px;
  }

  .dashboard-summary-label {
    font-size: 12px;
  }

  .dashboard-module-grid,
  .dashboard-detail-list {
    grid-template-columns: minmax(0, 1fr);
  }

  .dashboard-module-grid > :deep(.module-card),
  .dashboard-detail-list > .dashboard-contact-row {
    max-width: none;
  }
}

@media (max-width: 420px) {
  .dashboard-detail-scroll {
    padding-inline: 12px;
  }
}
</style>
