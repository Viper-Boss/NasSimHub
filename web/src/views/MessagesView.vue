<script setup lang="ts">
import { useCommunicationLabels } from '../components/workspace/communicationLabels'
import { computed, defineAsyncComponent, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import {
  CalendarClock,
  LibraryBig,
  LoaderCircle,
  Mail,
  MailOpen,
  MessageSquarePlus,
  Phone,
  Send,
  Star,
  Trash2,
  X
} from '@lucide/vue'
import { libraryText } from '../i18n/smsLibrary'
import { messageLibrary } from '../api/smsLibrary'
import { brandIndex, type BrandRule } from '../utils/smsInsight'
import type { LibraryRow, LibraryView } from '../utils/smsLibrary'
import BatchActionBar from '../components/BatchActionBar.vue'
import { ApiError } from '../api/types'
import { messageGuardMessages } from '../i18n/messageGuardMessages'
import type { Contact, LineSummary, MessageThread } from '../api/types'
import ContactHeaderIdentity from '../components/ContactHeaderIdentity.vue'
import ContactNumberActions from '../components/ContactNumberActions.vue'
import InfiniteScrollTrigger from '../components/InfiniteScrollTrigger.vue'
import FavoriteFilterButton from '../components/FavoriteFilterButton.vue'
import ContactSuggestInput from '../components/ContactSuggestInput.vue'
import LineSelector from '../components/LineSelector.vue'
import ListSkeleton from '../components/ListSkeleton.vue'
import ListSelectionToggle from '../components/ListSelectionToggle.vue'
import MessageThreadListItem from '../components/MessageThreadListItem.vue'
import SmsEvidence from './messages/SmsEvidence.vue'
import { anySmsAssistant, canTranslateSms, smsOverride, smsTopicLabel, smsTopics } from './messages/smsAssistant'
import FollowupShortcut from '../components/followups/FollowupShortcut.vue'
import SmsCodeShelf from '../components/SmsCodeShelf.vue'
import SelectControl from '../components/SelectControl.vue'
import SimOverviewButton from '../components/SimOverviewButton.vue'
import SmsCodeButton from '../components/SmsCodeButton.vue'
import { analyzeSms, signatureGroups, threadFacets, type SmsCategory } from '../utils/smsInsight'
import { groupedPhone, messageTime } from '../utils/homesimDisplay'
import SearchField from '../components/SearchField.vue'
import SelectableListRow from '../components/SelectableListRow.vue'
import StatePanel from '../components/StatePanel.vue'
import SwipeActionRow from '../components/SwipeActionRow.vue'
import ConversationSkeleton from '../components/skeletons/ConversationSkeleton.vue'
import LoadingSkeletonBoundary from '../components/skeletons/LoadingSkeletonBoundary.vue'
import CommunicationStart from '../components/workspace/CommunicationStart.vue'
import CommunicationListToolbar from '../components/workspace/CommunicationListToolbar.vue'
import FavoriteActionButton from '../components/workspace/FavoriteActionButton.vue'
import WorkspaceDetailActions from '../components/workspace/WorkspaceDetailActions.vue'
import WorkspaceDetailHeader from '../components/workspace/WorkspaceDetailHeader.vue'
import WorkspaceDetailPane from '../components/workspace/WorkspaceDetailPane.vue'
import WorkspaceListHeader from '../components/workspace/WorkspaceListHeader.vue'
import WorkspaceMasterDetail from '../components/workspace/WorkspaceMasterDetail.vue'
import LineTag from '../components/LineTag.vue'
import { useInitialLoadBarrier } from '../composables/useInitialLoadBarrier'
import { useDurablePageRefresh } from '../composables/useDurablePageRefresh'
import { useListArrivals } from '../composables/useListArrivals'
import { useListSelection } from '../composables/useListSelection'
import {
  messageComposeContextFromReference,
  messageComposeRoute,
  messageThreadKeyFromReference,
  messageThreadRoute
} from '../router/messageRoute'
import SmsScheduleDialog from '../components/workspace/SmsScheduleDialog.vue'
import type { ScheduledSMSDraft } from '../api/scheduledSMS'
import { homeTime } from '../components/workspace/communicationTime'
import { sessionReplies, smsDispatches, smsSessionRevision } from './messages/sessionDrafts'
import { latestMatchingSMS, smsEnvelope, validSMSRecipient, type SMSDispatch } from './messages/smsDispatch'
import { smsDispatchLabels } from './messages/smsDispatchLabels'
import { useReplyDrafts } from './messages/replyDrafts'
import { showError, showSuccess } from '../state/feedback'
import { requestConfirmation } from '../state/confirmation'
import { sessionState } from '../state/session'
import { openDialer } from '../state/ui'
import { formatRelativeDate, phoneDestination } from '../utils/format'
import {
  isContactPhoneCandidate,
  isOneWayMessageSender
} from '../utils/communicationAddress'
import {
  bootstrapResource,
  capabilityReason,
  contactForNumber,
  contactsResource,
  deleteMessageThread,
  deleteMessageThreads,
  displayPhoneNumber,
  lineForKey,
  lineKey,
  lineSupports,
  loadBootstrap,
  loadContacts,
  loadMessages,
  loadMoreMessages,
  loadMoreThreads,
  loadThreads,
  markThreadRead,
  markThreadsRead,
  markThreadsUnread,
  messageResources,
  messagesFor,
  messagePaginationFor,
  recentIncomingMessageIDs,
  recentIncomingThreadKeys,
  refreshContacts,
  refreshMessageWorkspace,
  setThreadsFavorite,
  sendMessage,
  threadReadErrors,
  threadIsUnread,
  threadsPagination,
  threadsResource
} from '../state/workspace'
import {
  lineSelectionState,
  lineNeedsConfirmation,
  offlineLineRecord,
  resolveLineChoice,
  selectLine
} from '../state/lineSelection'
import { hasSIMIdentity, lineIdentityChanged, lineIdentitySnapshot, lineTagFallback, lineTagLine } from '../utils/lineIdentity'
import { useDialRules } from '../state/dialRules'
import DialRuleNotice from '../components/DialRuleNotice.vue'
import {
  findRecipientThread,
  messageReturnRoute,
  messageThreadUsesLine
} from './messages/messageFlow'
import {
  canAcknowledgeMessageThread,
  messageViewportIsAtBottom
} from './messages/messageReadVisibility'

type MessageReadFilter = 'all' | 'unread' | 'read'

const copy = useCommunicationLabels()
const props = withDefaults(
  defineProps<{
    embeddedCompose?: boolean
    embeddedThreadKey?: string
    initialRecipient?: string
    initialRecipientName?: string
    contextLineKey?: string
  }>(),
  {
    embeddedCompose: false,
    embeddedThreadKey: '',
    initialRecipient: '',
    initialRecipientName: '',
    contextLineKey: ''
  }
)
const emit = defineEmits<{
  close: []
  sent: [threadKey?: string]
}>()

const route = useRoute()
const router = useRouter()
const i18n = useI18n()
const { t } = i18n
const sendCopy = computed(() => smsDispatchLabels(i18n.locale.value))
const SmsSendReview = defineAsyncComponent(() => import('./messages/SmsSendReview.vue'))
const SmsAssistant = defineAsyncComponent(() => import('./messages/SmsAssistant.vue'))
const AiTranslation = defineAsyncComponent(() => import('../components/AiTranslation.vue'))
const SmsLibrary=defineAsyncComponent(()=>import('../components/SmsLibrary.vue'))
const library=ref<LibraryView>()
const returningToLibrary = ref('')
const brands = ref<BrandRule[]>([])
const brandProblem = ref(false)
const brandLookup = computed(() => brandIndex(brands.value))
let brandRead: AbortController | undefined
function updateGroups(next: BrandRule[]) {
  brandRead?.abort()
  brandProblem.value = false
  brands.value = next
}
function closeLibrary() {
  library.value = undefined
  returningToLibrary.value = ''
}
function openLibrary(mode: LibraryView) {
  returningToLibrary.value = ''
  library.value = mode
}
watch(() => [sessionState.status,sessionState.userID,sessionState.role,...sessionState.allowedLineIDs].join('\0'), async () => {
  closeLibrary()
  updateGroups([])
  if (!sessionState.userID || props.embeddedThreadKey || props.embeddedCompose) return
  const request = brandRead = new AbortController()
  try {
    const result = await messageLibrary({ action: 'brands' }, request.signal)
    if (!request.signal.aborted) brands.value = result.brands || []
  } catch {
    if (!request.signal.aborted) brandProblem.value = true
  }
}, { immediate: true, flush: 'sync' })
onBeforeUnmount(() => brandRead?.abort())
async function locateSMS(row:LibraryRow){
  const key=row.line_id+'|'+row.peer
  const same=key===selectedKey.value&&!composingNew.value&&focusID.value===row.id
  returningToLibrary.value=key
  await router.push(messageThreadRoute(key, { ...messageFilterQuery(), focus: row.id }))
  if(selectedKey.value!==key) returningToLibrary.value=''
  if(same&&selectedThread.value?.key===key)void openThread(selectedThread.value)
}
const search = ref('')
const lineFilterKey = ref('all')
const signatureFilter = ref('')
const topicFilter = ref('')
const topics = computed<SmsCategory[]>(() => anySmsAssistant.value ? [...smsTopics, 'scam', 'normal'] : smsTopics)
watch(anySmsAssistant, enabled => {
  if (!enabled && ['scam', 'normal'].includes(topicFilter.value)) topicFilter.value = ''
})
const facetIndex = computed(() => {
  const results = new Map<string, ReturnType<typeof threadFacets>>()
  for (const thread of threadsResource.data) {
    if (lineFilterKey.value !== 'all' && thread.line_id !== lineFilterKey.value) continue
    results.set(thread.key, threadFacets(thread, messageResources[thread.key]?.data, brandLookup.value, smsOverride(thread.line_id)))
  }
  return results
})
const topicMap = computed(() => {
  const results = new Map<string, Set<SmsCategory>>()
  for (const [key, facets] of facetIndex.value) {
    const matches = signatureFilter.value ? facets.bySignature.get(signatureFilter.value) : facets.topics
    if (matches) results.set(key, matches)
  }
  return results
})
const topicOptions = computed(() => [
  { value: '', label: t('homesim.allTopics') },
  ...topics.value.map(key => ({
    value: key,
    label: smsTopicLabel(key, i18n.locale.value, t) + ' · ' + [...topicMap.value.values()].filter(group => group.has(key)).length
  }))
])
const senderGroups = computed(() => signatureGroups(threadsResource.data, facetIndex.value))
const signatureOptions = computed(() => [
  { value: '', label: t('homesim.allSignatures') },
  ...senderGroups.value.map(({ source, keys, unread }) => {
    const count = topicFilter.value
      ? keys.filter(key => facetIndex.value.get(key)?.bySignature.get(source)?.has(topicFilter.value as SmsCategory)).length
      : keys.length
    return {
      value: source,
      label: source,
      description: count + ' ' + t('homesim.senderNumbers') + (unread && !topicFilter.value ? ' · ●' : ''),
      disabled: !count
    }
  })
])

// The pane clips its children above the mobile navigation. Make long menus
// scroll inside the available space, including when the OTP shelf is visible.
function fitSmsOptions(event: Event) {
  const row = event.currentTarget as HTMLElement
  const pane = row.closest('.list-pane')
  if (pane) {
    const space = pane.getBoundingClientRect().bottom - row.getBoundingClientRect().bottom
    row.style.setProperty('--sms-options-height', Math.max(60, space - 8) + 'px')
  }
}
const messageFilter = ref<MessageReadFilter>(
  props.embeddedThreadKey || props.embeddedCompose
    ? 'all'
    : messageFilterFromRoute(route.query.filter)
)
const favoriteOnly = ref(
  !props.embeddedThreadKey &&
  !props.embeddedCompose &&
  route.query.favorite === '1'
)
const composingNew = ref(props.embeddedCompose)
const newRecipient = ref(props.initialRecipient)
const newRecipientName = ref(props.initialRecipientName)
const selectedLineKey = ref('')
const selectedRecipientPreferredLineID = ref('')
const composeContextLineKey = ref(props.contextLineKey)
const sending = ref(false)
// The guard's copy loads with this view rather than with the app, and is
// flushed synchronously so the first render has it rather than briefly
// painting raw key names.
watch(
  i18n.locale,
  locale => {
    i18n.mergeLocaleMessage(locale, {
      homesim: { fraudGuard: messageGuardMessages(locale) }
    })
  },
  { immediate: true, flush: 'sync' }
)

const sendError = ref('')
// The anti-fraud guard gets its own explanation rather than the raw server
// string: the API answers in English for logs and other clients, and a refusal
// the operator cannot read or act on is just a dead end.
const smsGuardBlocked = ref(false)
const threadDeleteError = ref('')
const deletingThreadKey = ref('')
const messagesViewport = ref<HTMLElement | null>(null)
const messagesEnd = ref<HTMLElement | null>(null)
const composerInput = ref<HTMLTextAreaElement | null>(null)
const viewportAtBottom = ref(false)
const retainedUnreadThreadKeys = ref(new Set<string>())
const manuallyUnreadThreadKeys = ref(new Set<string>())
const favoritePendingKey = ref('')
const batchBusy = ref(false)
const selection = useListSelection<MessageThread>(thread => thread.key)
const selecting = selection.active
const selectionCount = selection.count
const { loading: initialLoading, waitFor: waitForInitialLoad } = useInitialLoadBarrier()
useDurablePageRefresh(
  () => Promise.all([
    refreshContacts(),
    refreshMessageWorkspace(selectedKey.value)
  ]),
  { pairedReads: true, enabled: () => route.name === 'messages' }
)
const threadArrivals = useListArrivals(
  () => ({
    items: threadsResource.data,
    ready: threadsResource.status === 'ready',
    animate: !threadsPagination.loadingMore
  }),
  thread => thread.key
)

const embedded = computed(
  () => props.embeddedCompose || Boolean(props.embeddedThreadKey)
)
const selectedKey = computed(() =>
  props.embeddedThreadKey ||
  messageThreadKeyFromReference(route.params.threadRef)
)
const composeSlot = computed(() => 'compose:' + String(route.query.compose || ''))
watch(selectedKey, key => {
  if (!returningToLibrary.value || key === returningToLibrary.value) return
  if (key || route.query.compose) closeLibrary()
  else returningToLibrary.value = ''
})
const { draft, discard, snapshot, replies, record, retarget } = useReplyDrafts(
  selectedKey, composingNew, embedded.value ? undefined : sessionReplies,
  embedded.value ? undefined : composeSlot,
  () => ({
    recipient: activeRecipient.value,
    line: intendedLineID.value,
    identity: lineIdentitySnapshot(activeLine.value ?? offlineSendingLine.value)
  })
)
const scheduler = ref<{ message?: ScheduledSMSDraft; booked?: () => void } | null>(null)
let disposed = false
let composerGeneration = 0
const selectedThread = computed(() =>
  threadsResource.data.find(thread => thread.key === selectedKey.value)
)
const currentMessages = computed(() =>
  selectedKey.value ? messagesFor(selectedKey.value) : null
)
const currentMessagePagination = computed(() =>
  selectedThread.value ? messagePaginationFor(selectedThread.value.key) : null
)
const focusID = computed(() => !embedded.value && typeof route.query.focus === 'string' && /^[a-zA-Z0-9_-]{1,128}$/.test(route.query.focus) ? route.query.focus : '')
const locating = ref(false)
const focusMissing = ref(false)
let openGeneration = 0
// LoadingSkeletonBoundary may keep the conversation off the DOM after the
// request finishes. Center the target when its actual row is mounted.
function centerSearchTarget(row: HTMLElement) {
  if (!row.classList.contains('is-search-match')) return
  void nextTick(() => {
    const viewport = messagesViewport.value
    if (!viewport?.contains(row) || !row.classList.contains('is-search-match')) return
    focusMissing.value = false
    viewport.scrollTop += row.getBoundingClientRect().top - viewport.getBoundingClientRect().top -
      (viewport.clientHeight - row.offsetHeight) / 2
    updateMessageViewportPosition()
  })
}
const vSearchTarget = { mounted: centerSearchTarget }
const selectedReadError = computed(() =>
  selectedThread.value ? threadReadErrors[selectedThread.value.key] || '' : ''
)
const lines = computed(() => bootstrapResource.data?.lines || [])
const defaultLineID = computed(
  () => bootstrapResource.data?.line_settings.default_line_id || ''
)
const selectedLine = computed(() => lines.value.find(line => lineKey(line) === selectedLineKey.value))
const activeLine = computed(() =>
  composingNew.value ? selectedLine.value : activeLineForThread(selectedThread.value)
)
const existingRecipientThread = computed(() =>
  composingNew.value
    ? findRecipientThread(threadsResource.data, newRecipient.value, activeLine.value)
    : undefined
)
const replyThreadKey = computed(() => {
  const line = activeLine.value
  const thread = composingNew.value ? existingRecipientThread.value : selectedThread.value
  if (!thread || !line) return undefined
  return threadUsesLine(thread, line) ? thread.key : undefined
})
const messageUnavailable = computed(() => capabilityReason('message'))
const messageWriteUnavailable = computed(() =>
  threadsResource.status === 'forbidden' || sessionState.status !== 'authenticated' ||
  (sessionState.role !== 'admin' && Boolean(intendedLineID.value) && !sessionState.allowedLineIDs.includes(intendedLineID.value))
    ? t('messages.sendForbidden')
    : messageUnavailable.value
)
const dialUnavailable = computed(() => capabilityReason('dial'))
const messageFilters = computed<Array<{ value: MessageReadFilter; label: string }>>(() => [
  { value: 'all', label: t('common.all') },
  { value: 'unread', label: t('messages.unread') },
  { value: 'read', label: t('messages.read') }
])
watch(senderGroups, groups => {
  if (threadsResource.status === 'ready' && !groups.some(item => item.source === signatureFilter.value)) {
    signatureFilter.value = ''
  }
})
const filteredThreads = computed(() => {
  const query = search.value.trim().toLocaleLowerCase()
  const digits = query.replace(/\D/g, '')
  const filteredLine =
    lineFilterKey.value === 'all'
      ? undefined
      : lines.value.find(line => lineKey(line) === lineFilterKey.value)
  return threadsResource.data.filter(thread => {
    if (topicFilter.value && !topicMap.value.get(thread.key)?.has(topicFilter.value as SmsCategory)) return false
    if (signatureFilter.value && !topicMap.value.has(thread.key)) return false
    if (filteredLine && !threadUsesLine(thread, filteredLine)) return false
    if (favoriteOnly.value && !thread.favorite) return false
    if (
      messageFilter.value === 'unread' &&
      !threadIsUnread(thread) &&
      !retainedUnreadThreadKeys.value.has(thread.key)
    ) return false
    if (messageFilter.value === 'read' && threadIsUnread(thread)) return false
    if (!query) return true
    return (
      displayNameForThread(thread).toLocaleLowerCase().includes(query) ||
      thread.peer.toLocaleLowerCase().includes(query) ||
      (digits.length > 0 && thread.peer.replace(/\D/g, '').includes(digits)) ||
      (thread.last_content || '').toLocaleLowerCase().includes(query) ||
      (replies.get(thread.key)?.text || '').toLocaleLowerCase().includes(query) ||
      messageResources[thread.key]?.data.some(message => message.content.toLocaleLowerCase().includes(query))
    )
  })
})
const batchThreads = computed(() => selection.selected(filteredThreads.value))
const batchHasUnread = computed(() => batchThreads.value.some(threadIsUnread))
const batchAllFavorite = computed(
  () =>
    batchThreads.value.length > 0 &&
    batchThreads.value.every(thread => thread.favorite)
)
const activeRecipient = computed(() =>
  composingNew.value ? newRecipient.value.trim() : selectedThread.value?.peer || ''
)
const activeRecipientIsContactable = computed(() =>
  isContactPhoneCandidate(activeRecipient.value)
)
const selectedThreadIsOneWay = computed(() =>
  Boolean(!composingNew.value && selectedThread.value && isOneWayMessageSender(selectedThread.value.peer))
)
const activeContact = computed(() =>
  activeRecipientIsContactable.value ? contactForNumber(activeRecipient.value) : undefined
)
const activeLineID = computed(() => (activeLine.value ? lineKey(activeLine.value) : ''))
// The line this draft is meant for when its device is offline: the composer's
// selection, or the line the open conversation belongs to. The draft stays on
// it and says why it cannot be sent; it is not moved to another line.
const offlineSendingLine = computed(() =>
  offlineLineRecord(composingNew.value ? selectedLineKey.value : selectedThread.value?.line_id || '')
)
const intendedLineID = computed(() => composingNew.value ? selectedLineKey.value : selectedThread.value?.line_id || '')
// Existing conversations are pinned to their inbound SIM. Only new
// compositions may resolve a default and a written draft stays pinned.
const smsRoute = useDialRules(newRecipient, selectedRecipientPreferredLineID, composingNew, intendedLineID)
const destination = computed(() => record.value?.destination)
const changedSIM = computed(() => Boolean(destination.value && activeLine.value && (
  lineIdentityChanged(destination.value.identity, activeLine.value) ||
  (lineNeedsConfirmation(activeLineID.value) && !destination.value.confirmed)
)))
const envelope = computed(() => smsEnvelope({
  to: activeRecipient.value, line_id: intendedLineID.value, content: draft.value
}, (activeLine.value ?? offlineSendingLine.value)?.home_country_iso))
const dispatch = computed(() => draft.value.trim() ? smsDispatches.get(envelope.value) : undefined)
const dispatchWarning = computed(() => dispatch.value
  ? dispatch.value.state === 'pending' ? sendCopy.value.pending : sendCopy.value.uncertain
  : '')
const sendDisabledReason = computed(() => {
  if (messageWriteUnavailable.value) return messageWriteUnavailable.value
  if (selectedThreadIsOneWay.value) return t('messages.senderDoesNotAcceptReplies')
  if (!activeRecipient.value) return t('messages.selectRecipient')
  if (offlineSendingLine.value) return t('lines.deviceOfflineNoSwitch')
  if (intendedLineID.value && !activeLineID.value) return copy.value.otherLine
  if (!activeLineID.value) return t('messages.selectLine')
  if (changedSIM.value) return sendCopy.value.changed
  if (smsRoute.blocked.value) return t('messages.selectLine')
  if (!validSMSRecipient(activeRecipient.value)) return sendCopy.value.invalid
  if (lineSupports(activeLine.value, 'message') === false) {
    return t('messages.lineUnsupported')
  }
  if (!draft.value.trim()) return t('messages.enterMessage')
  if ([...draft.value.trim()].length > 1600) return copy.value.limit
  return ''
})

let lineSelectionOverridden = false
let composeReturnThreadKey = ''

function messageFilterFromRoute(value: unknown): MessageReadFilter {
  return value === 'unread' || value === 'read' ? value : 'all'
}

function messageFilterQuery(
  value = messageFilter.value
): { filter?: MessageReadFilter; favorite?: '1' } {
  return {
    ...(value === 'all' ? {} : { filter: value }),
    ...(favoriteOnly.value ? { favorite: '1' as const } : {})
  }
}

function setMessageFilter(value: MessageReadFilter): void {
  messageFilter.value = value
  if (embedded.value) return
  const query = { ...route.query }
  if (value === 'all') delete query.filter
  else query.filter = value
  void router.replace({ name: 'messages', params: route.params, query })
}

function setFavoriteFilter(value: boolean): void {
  favoriteOnly.value = value
  if (embedded.value) return
  const query = { ...route.query }
  if (value) query.favorite = '1'
  else delete query.favorite
  void router.replace({ name: 'messages', params: route.params, query })
}

function threadUsesLine(thread: MessageThread, line: LineSummary): boolean {
  return messageThreadUsesLine(thread, line)
}

function lineForThread(thread?: MessageThread): LineSummary | undefined {
  if (!thread) return undefined
  return lineForKey(thread.line_id)
}

function activeLineForThread(thread?: MessageThread): LineSummary | undefined {
  if (!thread) return undefined
  return lines.value.find(line => lineKey(line) === thread.line_id)
}

function threadLineFallback(thread: MessageThread): string {
  const line = lineForThread(thread)
  return lineTagFallback(line, thread.line_id)
}

function avatarForNumber(number: string): string {
  return contactForNumber(number)?.avatar || ''
}

function displayNameForThread(thread: MessageThread): string {
  return (
    contactForNumber(thread.peer)?.display_name ||
    thread.contact_name ||
    threadDisplayNumber(thread)
  )
}

function threadDisplayNumber(thread: MessageThread): string {
  // Chinese service senders such as 106… are not Beijing landlines.
  if (/^106\d{3,}$/.test(thread.peer) && lineForThread(thread)?.home_country_iso === 'CN') return thread.peer
  return displayPhoneNumber(thread.peer, thread.line_id)
}

async function contactSaved(contact: Contact): Promise<void> {
  if (composingNew.value) newRecipientName.value = contact.display_name
  await loadThreads(true)
}

function syncComposeLine(force = false): void {
  if (!composingNew.value) return
  // The resolved SIM becomes part of the draft. A background refresh or a
  // change to the global selection cannot move written text to a different SIM.
  if (destination.value?.line) {
    selectedLineKey.value = destination.value.line
    return
  }
  // A chosen line that disappears remains unavailable until reselected.
  const selectedStillExists = lines.value.some(line => lineKey(line) === selectedLineKey.value)
  if (!selectedStillExists && !offlineLineRecord(selectedLineKey.value)) lineSelectionOverridden = false
  if (!force && lineSelectionOverridden) return
  // Context, the contact's preference, then THE selected line -- as it is.
  // Resolving again when the lines change is safe for that reason: a line
  // that has gone offline resolves to itself, marked offline, and is shown as
  // such with sending disabled. It is never replaced by one that is up.
  selectedLineKey.value = resolveLineChoice('message', {
    contextKey: composeContextLineKey.value,
    preferredLineID: selectedRecipientPreferredLineID.value,
    ruleLineID: smsRoute.rule.value.id,
    number: newRecipient.value,
    requireKnownLine: true
  }).id
}

watch(
  lines,
  value => {
    if (
      lineFilterKey.value !== 'all' &&
      !value.some(line => lineKey(line) === lineFilterKey.value)
    ) lineFilterKey.value = 'all'
    syncComposeLine()
  },
  { immediate: true }
)

watch(
  [
    lines,
    defaultLineID,
    () => contactsResource.data,
    newRecipient,
    composingNew,
    () => smsRoute.rule.value.id,
    () => lineSelectionState.selectedLineID
  ],
  () => syncComposeLine()
)

watch(
  [() => route.params.threadRef, () => route.query.compose],
  ([, compose]) => {
    if (embedded.value) return
    // Filter changes also replace route.query but must leave the recipient intact.
    composerGeneration++
    scheduler.value = null
    locating.value = false
    focusMissing.value = false
    sendError.value = ''
    smsGuardBlocked.value = false
    const hasCompose = Object.prototype.hasOwnProperty.call(
      route.query,
      'compose'
    )
    const context = hasCompose
      ? messageComposeContextFromReference(compose)
      : undefined
    if (context) {
      composingNew.value = true
      const saved = replies.get(composeSlot.value)?.destination
      newRecipient.value = saved?.recipient ?? context.recipient
      newRecipientName.value = newRecipient.value === context.recipient ? context.name : ''
      selectedRecipientPreferredLineID.value = ''
      composeContextLineKey.value = saved?.line || context.lineKey
      lineSelectionOverridden = false
      syncComposeLine(true)
      return
    }
    composingNew.value = false
    selectedRecipientPreferredLineID.value = ''
    composeContextLineKey.value = ''
  },
  { immediate: true }
)

watch(
  () => route.query.filter,
  value => {
    if (!embedded.value) messageFilter.value = messageFilterFromRoute(value)
  }
)

watch(
  () => route.query.favorite,
  value => {
    if (!embedded.value) favoriteOnly.value = value === '1'
  }
)

watch([messageFilter, favoriteOnly], () => {
  retainedUnreadThreadKeys.value.clear()
  selection.clear()
})

watch([search, lineFilterKey, signatureFilter, topicFilter], () => selection.clear())

watch(filteredThreads, threads => selection.reconcile(threads))

watch(
  [selectedKey, () => selectedThread.value?.key || '', composingNew, focusID],
  () => {
    if (composingNew.value || !selectedKey.value) return
    const thread = selectedThread.value
    if (thread) {
      void openThread(thread)
    } else if (threadsPagination.hasMore && !threadsPagination.loadingMore && !threadsPagination.error) {
      void loadMoreThreads()
    }
  },
  { immediate: true }
)

watch(
  () => [threadsPagination.hasMore, threadsPagination.loadingMore] as const,
  () => {
    if (
      composingNew.value ||
      !selectedKey.value ||
      selectedThread.value ||
      !threadsPagination.hasMore ||
      threadsPagination.error ||
      threadsPagination.loadingMore
    ) return
    void loadMoreThreads()
  },
  { immediate: true }
)

watch(
  () => currentMessages.value?.data,
  (messages, previousMessages) => {
    if (!messages || messages === previousMessages) return
    const followLatest =
      !locating.value && viewportAtBottom.value && messageDocumentIsReadable()
    void reconcileRenderedMessages(followLatest)
  }
)

function scrollToEnd(): void {
  void nextTick(() => {
    scrollMessageViewportToEnd()
    updateMessageViewportPosition()
  })
}

function scrollMessageViewportToEnd(): void {
  const viewport = messagesViewport.value
  if (viewport) {
    viewport.scrollTop = viewport.scrollHeight
    return
  }
  messagesEnd.value?.scrollIntoView({ block: 'end' })
}

function updateMessageViewportPosition(): void {
  const viewport = messagesViewport.value
  viewportAtBottom.value = Boolean(
    viewport && messageViewportIsAtBottom(viewport)
  )
}

function messageDocumentIsReadable(): boolean {
  return document.visibilityState === 'visible' && document.hasFocus()
}

async function reconcileRenderedMessages(followLatest: boolean): Promise<void> {
  await nextTick()
  if (followLatest && messageDocumentIsReadable()) {
    scrollMessageViewportToEnd()
  }
  updateMessageViewportPosition()
  await acknowledgeSelectedThreadRead()
}

async function openThread(thread: MessageThread): Promise<void> {
  // A cached conversation is only a rendering optimization. Reopening a
  // thread always reads the database so hidden caches never need invalidation
  // state of their own.
  const requested = focusID.value
  const generation = ++openGeneration
  const stale = () => disposed || generation !== openGeneration || composingNew.value ||
    selectedKey.value !== thread.key || requested !== focusID.value
  locating.value = Boolean(requested)
  focusMissing.value = false
  const messages = await loadMessages(thread, true)
  if (stale()) return
  if (!messages) { locating.value = false; return }
  if (requested) {
    const cursors = new Set<string>()
    const page = messagePaginationFor(thread.key)
    while (!currentMessages.value?.data.some(message => message.id === requested) &&
      page.hasMore && !page.error && !page.loadingMore && page.nextCursor &&
      !cursors.has(page.nextCursor) && cursors.size < 200) {
      cursors.add(page.nextCursor)
      if (!await loadMoreMessages(thread)) break
      if (stale()) return
    }
    await nextTick()
    if (stale()) return
    focusMissing.value = !currentMessages.value?.data.some(message => message.id === requested)
    locating.value = false
    // A new focus in the same thread may reuse an already mounted row.
    await nextTick()
    if (stale()) return
    const row = messagesViewport.value?.querySelector<HTMLElement>('.message-row.is-search-match')
    if (row) centerSearchTarget(row)
    updateMessageViewportPosition()
    return
  }
  await nextTick()
  if (stale()) return
  scrollMessageViewportToEnd()
  updateMessageViewportPosition()
  await acknowledgeSelectedThreadRead(true)
}

async function acknowledgeSelectedThreadRead(retry = false): Promise<void> {
  const current = selectedThread.value
  if (
    !current || locating.value || focusMissing.value ||
    (!retry && Boolean(threadReadErrors[current.key])) ||
    !canAcknowledgeMessageThread({
      selected: selectedKey.value === current.key,
      messagesReady: currentMessages.value?.status === 'ready',
      unread: threadIsUnread(current),
      composing: composingNew.value,
      manuallyUnread: manuallyUnreadThreadKeys.value.has(current.key),
      documentVisible: document.visibilityState === 'visible',
      windowFocused: document.hasFocus(),
      atBottom: viewportAtBottom.value
    })
  ) return
  await markThreadReadInView(current)
}

function onMessagesScroll(): void {
  updateMessageViewportPosition()
  if (viewportAtBottom.value) void acknowledgeSelectedThreadRead()
}

async function loadOlderMessages(): Promise<void> {
  if (locating.value) return
  const thread = selectedThread.value
  const viewport = messagesViewport.value
  if (!thread || !viewport) return
  const previousHeight = viewport.scrollHeight
  const previousTop = viewport.scrollTop
  await loadMoreMessages(thread)
  if (selectedThread.value?.key !== thread.key) return
  await nextTick()
  const currentViewport = messagesViewport.value
  if (!currentViewport) return
  currentViewport.scrollTop =
    previousTop + currentViewport.scrollHeight - previousHeight
  updateMessageViewportPosition()
}

function onMessageDocumentVisibilityChange(): void {
  if (document.visibilityState === 'visible') {
    void reconcileRenderedMessages(false)
  }
}

function onMessageWindowFocus(): void {
  void reconcileRenderedMessages(false)
}

function markThreadReadInView(thread: MessageThread): Promise<boolean> {
  if (messageFilter.value === 'unread') {
    retainedUnreadThreadKeys.value.add(thread.key)
  }
  return markThreadRead(thread)
}

async function markThreadUnreadInView(thread: MessageThread): Promise<void> {
  const alreadyManual = manuallyUnreadThreadKeys.value.has(thread.key)
  manuallyUnreadThreadKeys.value.add(thread.key)
  try {
    await markThreadsUnread([thread])
  } catch (error) {
    if (!alreadyManual) manuallyUnreadThreadKeys.value.delete(thread.key)
    throw error
  }
}

function toggleThreadRead(thread: MessageThread): Promise<boolean | void> {
  return threadIsUnread(thread)
    ? markThreadReadInView(thread)
    : markThreadUnreadInView(thread)
}

function retryThreadRead(): void {
  void acknowledgeSelectedThreadRead(true)
}

function chooseThread(key: string): void {
  manuallyUnreadThreadKeys.value.delete(key)
  composeReturnThreadKey = ''
  if (!composingNew.value && selectedKey.value === key) {
    void acknowledgeSelectedThreadRead(true)
    return
  }
  void router.push(messageThreadRoute(key, messageFilterQuery()))
}

async function refreshAfterCodeDeletion(threadKeys: string[]): Promise<void> {
  if (!threadKeys.length) return
  for (const key of threadKeys) delete messageResources[key]
  await loadThreads(true)
  if (composingNew.value || !threadKeys.includes(selectedKey.value)) return
  if (selectedThread.value) await loadMessages(selectedThread.value, true)
  else await router.replace({ name: 'messages', query: messageFilterQuery() })
}

async function removeThread(thread: MessageThread): Promise<void> {
  const confirmed = await requestConfirmation({
    title: t('messages.deleteConfirmTitle'),
    message: t('messages.deleteConfirmMessage', {
      name: displayNameForThread(thread)
    }),
    confirmLabel: t('common.delete'),
    tone: 'danger'
  })
  if (!confirmed) return
  deletingThreadKey.value = thread.key
  threadDeleteError.value = ''
  try {
    await deleteMessageThread(thread)
    discard(thread.key)
    if (selectedKey.value === thread.key) {
      if (embedded.value) emit('close')
      else await router.replace({ name: 'messages', query: messageFilterQuery() })
    }
  } catch (error) {
    threadDeleteError.value =
      error instanceof Error ? error.message : t('messages.deleteFailed')
  } finally {
    deletingThreadKey.value = ''
  }
}

async function toggleFavorite(thread: MessageThread): Promise<void> {
  if (favoritePendingKey.value) return
  favoritePendingKey.value = thread.key
  threadDeleteError.value = ''
  try {
    await setThreadsFavorite([thread], !thread.favorite)
  } catch (error) {
    threadDeleteError.value =
      error instanceof Error ? error.message : t('messages.favoriteFailed')
  } finally {
    favoritePendingKey.value = ''
  }
}

async function batchSetRead(read: boolean): Promise<void> {
  if (batchBusy.value || batchThreads.value.length === 0) return
  batchBusy.value = true
  threadDeleteError.value = ''
  try {
    if (read) await markThreadsRead(batchThreads.value)
    else {
      const insertedManualKeys: string[] = []
      for (const thread of batchThreads.value) {
        if (!manuallyUnreadThreadKeys.value.has(thread.key)) {
          insertedManualKeys.push(thread.key)
        }
        manuallyUnreadThreadKeys.value.add(thread.key)
      }
      try {
        await markThreadsUnread(batchThreads.value)
      } catch (error) {
        for (const key of insertedManualKeys) {
          manuallyUnreadThreadKeys.value.delete(key)
        }
        throw error
      }
    }
  } catch (error) {
    threadDeleteError.value =
      error instanceof Error ? error.message : t('runtime.requestFailed')
  } finally {
    batchBusy.value = false
  }
}

async function batchSetFavorite(favorite: boolean): Promise<void> {
  if (batchBusy.value || batchThreads.value.length === 0) return
  batchBusy.value = true
  threadDeleteError.value = ''
  try {
    await setThreadsFavorite(batchThreads.value, favorite)
  } catch (error) {
    threadDeleteError.value =
      error instanceof Error ? error.message : t('messages.favoriteFailed')
  } finally {
    batchBusy.value = false
  }
}

async function batchDelete(): Promise<void> {
  const threads = batchThreads.value
  if (batchBusy.value || threads.length === 0) return
  const confirmed = await requestConfirmation({
    title: t('messages.deleteSelectedTitle'),
    message: t('messages.deleteSelectedMessage', { count: threads.length }),
    confirmLabel: t('common.delete'),
    tone: 'danger'
  })
  if (!confirmed) return
  batchBusy.value = true
  threadDeleteError.value = ''
  try {
    const deletedKeys = new Set(threads.map(thread => thread.key))
    await deleteMessageThreads(threads)
    deletedKeys.forEach(discard)
    if (deletedKeys.has(selectedKey.value)) {
      await router.replace({ name: 'messages', query: messageFilterQuery() })
    }
    selection.exit()
  } catch (error) {
    threadDeleteError.value =
      error instanceof Error ? error.message : t('messages.deleteFailed')
  } finally {
    batchBusy.value = false
  }
}

function toggleSelectionMode(): void {
  selection.toggleMode()
}

function onSelectionKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape' && selection.active.value) selection.exit()
}

function startMessage(): void {
  if (messageWriteUnavailable.value || composingNew.value) return
  composeReturnThreadKey = selectedThread.value?.key || ''
  void router.push(
    messageComposeRoute(
      { recipient: '', name: '', lineKey: '' },
      messageFilterQuery()
    )
  )
}

function chooseRecipient(suggestion: {
  contact: Contact
  phone: { number: string; normalized_number?: string }
}): void {
  newRecipient.value = phoneDestination(suggestion.phone)
  newRecipientName.value = suggestion.contact.display_name
  selectedRecipientPreferredLineID.value = suggestion.contact.preferred_line_id || ''
  syncComposeLine()
}

function editRecipient(value: string): void {
  newRecipient.value = value
  newRecipientName.value = ''
  selectedRecipientPreferredLineID.value = ''
  retarget()
}

function backToList(): void {
  if (embedded.value) {
    draft.value = ''
    sendError.value = ''
    smsGuardBlocked.value = false
    emit('close')
    return
  }
  const destination = messageReturnRoute(composeReturnThreadKey)
  composeReturnThreadKey = ''
  void router.push({ ...destination, query: messageFilterQuery() })
}

function viewExistingRecipientThread(): void {
  const thread = existingRecipientThread.value
  if (thread) chooseThread(thread.key)
}

function changeSendingLine(): void {
  if (composingNew.value) lineSelectionOverridden = true
  // Choosing a sending line chooses THE line: the top bar and the dialer read
  // the same selection.
  if (composingNew.value) {
    composeContextLineKey.value = selectedLineKey.value
    retarget()
    selectLine(selectedLineKey.value)
  }
  sendError.value = ''
  smsGuardBlocked.value = false
}

function openSchedule(): void {
  if (sendDisabledReason.value || sending.value || dispatch.value) return
  const outgoing = snapshot()
  const message = { to: activeRecipient.value, line_id: activeLineID.value, content: draft.value.trim() }
  scheduler.value = {
    message,
    booked: () => {
      scheduler.value = {}
      if (!disposed && !changedSIM.value && outgoing.unchanged() && message.to === activeRecipient.value && message.line_id === activeLineID.value) draft.value = ''
    }
  }
}

async function submit(): Promise<void> {
  if (sendDisabledReason.value || sending.value) return
  if (!dispatch.value) await sendDraft()
}

async function reviewSend(attempt: SMSDispatch, retry: boolean): Promise<void> {
  if (attempt !== dispatch.value || attempt.state !== 'uncertain' || sending.value) return
  const current = snapshot()
  const generation = composerGeneration
  const labels = sendCopy.value
  const confirmed = await requestConfirmation({
    title: retry ? labels.retryTitle : labels.releaseTitle,
    message: retry ? labels.retryBody : labels.releaseBody,
    confirmLabel: retry ? labels.retry : labels.release
  })
  if (!confirmed || disposed || generation !== composerGeneration ||
    !current.unchanged() || dispatch.value !== attempt || messageWriteUnavailable.value) return
  if (retry) await sendDraft(attempt)
  else smsDispatches.close(attempt)
}

async function sendDraft(retry?: SMSDispatch): Promise<void> {
  if (sendDisabledReason.value || sending.value || disposed ||
    lineIdentityChanged(retry?.identity, activeLine.value)) return
  const outgoing = snapshot()
  const generation = composerGeneration
  const session = smsSessionRevision.value
  const recipient = activeRecipient.value
  const lineID = activeLineID.value
  const attempt = smsDispatches.start(envelope.value, lineIdentitySnapshot(activeLine.value), retry)
  if (!attempt) return
  const ownsDraft = () => !disposed && generation === composerGeneration && session === smsSessionRevision.value &&
    activeRecipient.value === recipient && activeLineID.value === lineID && !changedSIM.value && outgoing.unchanged()
  sending.value = true
  sendError.value = ''
  smsGuardBlocked.value = false
  try {
    const replyKey = replyThreadKey.value
    const result = await sendMessage({
      thread_key: replyKey,
      request_id: attempt.id,
      line_id: activeLineID.value,
      to: activeRecipient.value,
      content: draft.value.trim()
    })
    if (!latestMatchingSMS([result.message], attempt)) throw new ApiError(sendCopy.value.uncertain, 0, 'invalid_response')
    if (!smsDispatches.close(attempt)) return
    // Late responses must not wipe new text or navigate out of another thread.
    const current = ownsDraft()
    if (!lineIdentityChanged(attempt.identity, lineForKey(lineID))) outgoing.clearReply()
    if (!current) {
      if (!disposed) showSuccess(t('messages.sent'))
      return
    }
    const sentThread = result.thread
    if (props.embeddedCompose) {
      emit('sent', sentThread?.key)
      return
    }
    if (!sentThread && composingNew.value) showSuccess(t('messages.sent'))
    if (sentThread && (composingNew.value || sentThread.key !== replyKey)) {
      await router.replace(
        messageThreadRoute(sentThread.key, messageFilterQuery())
      )
      if (disposed || selectedKey.value !== sentThread.key) return
    }
    scrollToEnd()
  } catch (error) {
    if (session !== smsSessionRevision.value) return
    smsDispatches.fail(attempt, error, retry)
    if (!ownsDraft()) {
      if (!disposed) showError(smsDispatches.get(attempt) ? sendCopy.value.uncertain : t('messages.sendFailed'))
      return
    }
    if (error instanceof ApiError && error.code === 'fraud_guard') {
      // The notice replaces the raw error rather than joining it: the server
      // answers in English for logs and other clients, and showing both would
      // say the same thing twice, once unreadably.
      smsGuardBlocked.value = true
      sendError.value = ''
    } else {
      sendError.value = dispatch.value ? '' : error instanceof Error ? error.message : t('messages.sendFailed')
    }
  } finally {
    if (session === smsSessionRevision.value) sending.value = false
  }
}

function resizeComposer(): void {
  const input = composerInput.value
  if (!input) return

  input.style.height = 'auto'
  const maxHeight = 120
  const nextHeight = Math.min(Math.max(input.scrollHeight, 42), maxHeight)
  input.style.height = `${nextHeight}px`
  input.style.overflowY = input.scrollHeight > maxHeight ? 'auto' : 'hidden'
}

function handleComposerKeydown(event: KeyboardEvent): void {
  if (
    event.key !== 'Enter' ||
    event.shiftKey ||
    event.altKey ||
    event.isComposing ||
    event.keyCode === 229
  ) return

  event.preventDefault()
  void submit()
}

function callCurrent(): void {
  if (
    dialUnavailable.value ||
    !activeRecipient.value ||
    !activeRecipientIsContactable.value
  ) return
  openDialer(
    activeRecipient.value,
    composingNew.value ? newRecipientName.value : selectedThread.value?.contact_name || '',
    intendedLineID.value
  )
}

function statusLabel(status: 'submitted' | 'delivered' | 'failed' | ''): string {
  if (status === 'submitted') return t('messages.submitted')
  if (status === 'delivered') return t('messages.delivered')
  if (status === 'failed') return t('messages.sendFailed')
  return ''
}

onMounted(() => {
  window.addEventListener('keydown', onSelectionKeydown)
  window.addEventListener('focus', onMessageWindowFocus)
  document.addEventListener(
    'visibilitychange',
    onMessageDocumentVisibilityChange
  )
  void waitForInitialLoad(
    embedded.value
      ? [() => loadBootstrap(), () => loadContacts(), () => loadThreads()]
      : [
          () => loadBootstrap(),
          () => refreshContacts(),
          () => refreshMessageWorkspace(selectedKey.value)
        ]
  )
  void reconcileRenderedMessages(false)
  void nextTick(resizeComposer)
})

watch(draft, () => {
  void nextTick(resizeComposer)
})
watch([activeLine, intendedLineID], ([line, id]) => {
  if (record.value && !destination.value?.identity && line && id) retarget()
})
watch([record, selectedKey], () => {
  sendError.value = ''
  smsGuardBlocked.value = false
})
watch([record, sendDisabledReason, dispatch, selectedKey], () => {
  // A scheduled message is only valid while this exact draft can still send.
  if (scheduler.value?.message) scheduler.value = null
})
watch(smsSessionRevision, () => {
  composerGeneration++
  replies.clear()
  scheduler.value = null
  sending.value = false
  sendError.value = ''
  smsGuardBlocked.value = false
  newRecipient.value = ''
  newRecipientName.value = ''
  composeContextLineKey.value = ''
  selectedRecipientPreferredLineID.value = ''
  selectedLineKey.value = ''
  lineSelectionOverridden = false
}, { flush: 'sync' })

onBeforeUnmount(() => {
  disposed = true
  window.removeEventListener('keydown', onSelectionKeydown)
  window.removeEventListener('focus', onMessageWindowFocus)
  document.removeEventListener(
    'visibilitychange',
    onMessageDocumentVisibilityChange
  )
})
</script>

<template>
  <WorkspaceMasterDetail
    class="messages-workspace"
    :has-selection="Boolean(selectedThread || composingNew)"
    :embedded="embedded"
    :batch-selecting="selecting"
  >
    <template #before-list>
      <div v-show="!selecting && !signatureFilter && !topicFilter" class="message-codes-pane">
        <SmsCodeShelf
          v-if="threadsResource.status === 'ready'"
          :brands="brandLookup"
          :threads="threadsResource.data"
          :line-filter="lineFilterKey"
          :selected-key="composingNew ? '' : selectedKey"
          @select="chooseThread"
          @deleted="refreshAfterCodeDeletion"
          @vault="openLibrary('vault')"
        >
          <template #actions>
            <button type="button" class="message-library-button" aria-haspopup="dialog" @click="openLibrary('all')">
              <LibraryBig :size="15"/>{{libraryText(i18n.locale.value,'tools')}}
            </button>
            <SimOverviewButton />
          </template>
        </SmsCodeShelf>
      </div>
    </template>
    <template #list>
      <WorkspaceListHeader
        :title="t('shell.messages')"
        compact-mode="floating-action"
        :count="
          !initialLoading && threadsResource.status === 'ready'
            ? filteredThreads.length
            : undefined
        "
      >
        <template #actions>
          <button
            class="pane-create-button mobile-list-fab"
            type="button"
            :disabled="Boolean(messageWriteUnavailable)"
            :title="messageWriteUnavailable || t('dashboard.newMessage')"
            @click="startMessage"
          >
            <MessageSquarePlus :size="19" />
            <span>{{ t('dashboard.newMessage') }}</span>
          </button>
        </template>
      </WorkspaceListHeader>
      <CommunicationListToolbar
        :filter-columns="3"
        :has-line-filter="lines.length > 1"
      >
        <template #primary>
          <ListSelectionToggle
            :active="selecting"
            :label="t('common.selectMultiple')"
            :done-label="t('common.done')"
            :disabled="threadsResource.status !== 'ready' || threadsResource.data.length === 0"
            @toggle="toggleSelectionMode"
          />
          <SearchField v-model="search" :placeholder="t('common.search')" />
          <LineSelector
            v-if="lines.length > 1"
            v-model="lineFilterKey"
            class="message-line-filter"
            :lines="lines"
            :default-line-id="defaultLineID"
            :label="t('messages.lineFilter')"
            include-all
            filter-mode
            :all-label="t('messages.allLines')"
            :all-description="t('messages.allLinesDescription')"
          />
        </template>
        <template #primaryTrailing>
          <button type="button" class="icon-button schedule-control" :title="copy.list" :aria-label="copy.list" @click="scheduler = {}">
            <CalendarClock :size="17" />
          </button>
        </template>
        <template #filters>
          <div class="segmented-control" :aria-label="t('messages.filter')">
            <button
              v-for="item in messageFilters"
              :key="item.value"
              type="button"
              :class="{ 'is-active': messageFilter === item.value }"
              :aria-pressed="messageFilter === item.value"
              @click="setMessageFilter(item.value)"
            >
              {{ item.label }}
            </button>
          </div>
          <FavoriteFilterButton
            :active="favoriteOnly"
            :label="t('messages.favoriteOnly')"
            @toggle="setFavoriteFilter(!favoriteOnly)"
          />
        </template>
      </CommunicationListToolbar>
      <div
        v-if="!selecting && (threadsResource.data.length || topicFilter || signatureFilter)"
        class="homesim-signature-filter"
        @pointerdown.capture="fitSmsOptions"
        @keydown.capture="fitSmsOptions"
      >
        <SelectControl v-model="topicFilter" :label="t('homesim.topic')" :options="topicOptions" />
        <SelectControl
          v-if="senderGroups.length || signatureFilter"
          v-model="signatureFilter"
          :label="t('homesim.signatureGroup')"
          :options="signatureOptions"
        />
        <small v-if="signatureFilter || topicFilter">
          {{ signatureFilter ? t('homesim.signatureHint') : t('homesim.topicHelp') }}
        </small>
      </div>
      <p
        v-if="
          threadsResource.status === 'ready' &&
          (threadsResource.error || threadDeleteError)
        "
        class="field-error pane-error"
        role="alert"
      >
        {{ threadDeleteError || threadsResource.error }}
      </p>

      <LoadingSkeletonBoundary
        :loading="initialLoading || threadsResource.status === 'loading'"
      >
        <template #skeleton>
          <ListSkeleton :label="t('messages.loading')" />
        </template>
        <StatePanel
          v-if="threadsResource.status === 'forbidden'"
          state="forbidden"
          :title="t('messages.forbidden')"
          :detail="threadsResource.error"
        />
        <StatePanel
          v-else-if="threadsResource.status === 'error'"
          state="error"
          :title="t('messages.loadFailed')"
          :detail="threadsResource.error"
          retryable
          @retry="loadThreads(true)"
        />
        <div v-else class="item-list">
        <div
          v-if="
            filteredThreads.length === 0 &&
            !threadsPagination.hasMore &&
            !threadsPagination.loadingMore
          "
          class="message-list-empty"
        >
          <StatePanel
            state="empty"
            :title="
              search || signatureFilter || topicFilter || messageFilter !== 'all' || favoriteOnly || lineFilterKey !== 'all'
                ? t('messages.noMatches')
                : t('messages.empty')
            "
          />
          <button
            v-if="!search && !messageWriteUnavailable"
            class="secondary-button"
            type="button"
            @click="startMessage"
          >
            <MessageSquarePlus :size="17" />
            {{ t('dashboard.newMessage') }}
          </button>
        </div>
        <template v-else>
          <SelectableListRow
            v-for="thread in filteredThreads"
            :key="thread.key"
            :active="selecting"
            :selected="selection.has(thread)"
            :arriving="
              threadArrivals.isArriving(thread.key) ||
              recentIncomingThreadKeys[thread.key]
            "
            :label="t('common.selectItem', { name: displayNameForThread(thread) })"
            @toggle="selection.toggle(thread)"
          >
            <SwipeActionRow
              can-read
              :read-mode="threadIsUnread(thread) ? 'read' : 'unread'"
              :read-label="
                threadIsUnread(thread)
                  ? t('common.markRead')
                  : t('common.markUnread')
              "
              :delete-label="t('common.delete')"
              :disabled="
                selecting ||
                Boolean(deletingThreadKey) ||
                favoritePendingKey === thread.key
              "
              @read="toggleThreadRead(thread)"
              @delete="removeThread(thread)"
            >
              <MessageThreadListItem
                :thread="thread"
                :has-draft="Boolean(replies.get(thread.key)?.text.trim())"
                :name="displayNameForThread(thread)"
                :peer="threadDisplayNumber(thread)"
                :show-sender="Boolean(signatureFilter || topicFilter)"
                :avatar="avatarForNumber(thread.peer)"
                :contact-bound="Boolean(thread.contact_id || contactForNumber(thread.peer))"
                :line="lineTagLine(lineForThread(thread), thread.line_id)"
                :line-fallback="threadLineFallback(thread)"
                :selected="thread.key === selectedKey && !composingNew"
                :favorite-interactive="false"
                @select="chooseThread"
              />
            </SwipeActionRow>
          </SelectableListRow>
        </template>
        <InfiniteScrollTrigger
          :has-more="threadsPagination.hasMore"
          :loading="threadsPagination.loadingMore"
          :error="threadsPagination.error"
          :loading-label="t('messages.loading')"
          :retry-label="t('common.retry')"
          @load="loadMoreThreads"
        />
        </div>
      </LoadingSkeletonBoundary>
      <BatchActionBar
        v-if="selecting"
        :selected="selectionCount"
        :total="filteredThreads.length"
        :selected-label="t('common.selectedCount', { count: selectionCount })"
        :select-all-label="t('common.selectAll')"
        :clear-all-label="t('common.clearAll')"
        :done-label="t('common.done')"
        :busy="batchBusy"
        @select-all="selection.selectAll(filteredThreads)"
        @done="selection.exit"
      >
        <button
          v-if="batchThreads.length > 0"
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
          v-if="batchThreads.length > 0"
          type="button"
          :disabled="batchBusy"
          :title="
            batchAllFavorite
              ? t('messages.unfavorite')
              : t('messages.favorite')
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
                ? t('messages.unfavorite')
                : t('messages.favorite')
            }}
          </span>
        </button>
        <button
          v-if="batchThreads.length > 0"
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
      <SmsScheduleDialog
        v-if="scheduler"
        :message="scheduler.message"
        @close="scheduler = null"
        @booked="scheduler?.booked?.()"
      />
      <WorkspaceDetailPane
        class="conversation-pane"
        :content-key="
          initialLoading
            ? null
            : composingNew
              ? 'compose'
              : selectedThread?.key
        "
      >
        <WorkspaceDetailHeader>
          <template v-if="composingNew" #leading>
            <button
              class="icon-button mobile-compose-cancel"
              type="button"
              :title="t('messages.cancelNew')"
              :aria-label="t('messages.cancelNew')"
              @click="backToList"
            >
              <X :size="20" />
            </button>
          </template>
          <template #identity>
            <template v-if="composingNew">
              <div class="conversation-recipient">
                <ContactSuggestInput
                  :model-value="newRecipient"
                  :contacts="contactsResource.data"
                  autofocus
                  @update:model-value="editRecipient"
                  @select="chooseRecipient"
                />
                <LineSelector
                  v-if="lines.length > 0"
                  v-model="selectedLineKey"
                  class="compose-line-select"
                  :lines="lines"
                  :offline-line="composingNew ? offlineSendingLine : undefined"
                  :default-line-id="defaultLineID"
                  :label="t('messages.sendingLine')"
                  capability="message"
                  compact
                  :unavailable-label="t('messages.unsupported')"
                  @change="changeSendingLine"
                />
                <p v-else class="unavailable-note">
                  {{ t('messages.noAvailableLines') }}
                </p>
                <small v-if="newRecipientName">{{ newRecipientName }}</small>
              </div>
            </template>
            <ContactHeaderIdentity
              v-else-if="selectedThread"
              channel="message"
              :name="displayNameForThread(selectedThread)"
              :number="threadDisplayNumber(selectedThread)"
              :avatar="avatarForNumber(selectedThread.peer)"
              :contact-bound="Boolean(
                selectedThread.contact_id || contactForNumber(selectedThread.peer)
              )"
              :line="lineTagLine(lineForThread(selectedThread), selectedThread.line_id)"
              :line-fallback="threadLineFallback(selectedThread)"
            />
          </template>
          <template v-if="selectedThread && !composingNew" #actions>
            <WorkspaceDetailActions>
              <template #primary>
                <button
                  v-if="activeRecipientIsContactable"
                  class="icon-button"
                  type="button"
                  :disabled="Boolean(dialUnavailable) || !activeRecipient"
                  :title="dialUnavailable || t('calls.dial')"
                  @click="callCurrent"
                >
                  <Phone :size="19" />
                </button>
              </template>
              <template #secondary>
                <ContactNumberActions
                  v-if="activeRecipientIsContactable"
                  :number="selectedThread.peer"
                  :contact="activeContact"
                  compact
                  @saved="contactSaved"
                />
                <button
                  class="icon-button icon-button--danger desktop-delete-action"
                  type="button"
                  :disabled="Boolean(deletingThreadKey)"
                  :title="t('messages.delete')"
                  @click="removeThread(selectedThread)"
                >
                  <Trash2 :size="18" />
                </button>
                <FavoriteActionButton
                  :active="selectedThread.favorite"
                  :disabled="Boolean(favoritePendingKey)"
                  :activate-label="t('messages.favorite')"
                  :deactivate-label="t('messages.unfavorite')"
                  @toggle="toggleFavorite(selectedThread)"
                />
              </template>
            </WorkspaceDetailActions>
          </template>
        </WorkspaceDetailHeader>

        <button v-if="returningToLibrary" type="button" class="message-library-button library-return"
          @click="returningToLibrary=''">
          <LibraryBig :size="16"/>{{ libraryText(i18n.locale.value,'backResults') }}
        </button>

        <div
          ref="messagesViewport"
          class="messages-scroll"
          @scroll="onMessagesScroll"
        >
          <p v-if="locating || focusMissing" class="focus-status" role="status">{{ locating ? copy.locating : copy.missing }}</p>
          <p v-if="selectedReadError" class="message-read-error" role="alert">
            <span>{{ selectedReadError }}</span>
            <button class="text-button" type="button" @click="retryThreadRead">
              {{ t('common.retry') }}
            </button>
          </p>
          <InfiniteScrollTrigger
            v-if="
              !composingNew &&
              currentMessages?.status === 'ready' &&
              currentMessagePagination
            "
            :has-more="currentMessagePagination.hasMore"
            :loading="currentMessagePagination.loadingMore"
            :error="currentMessagePagination.error"
            :loading-label="t('messages.loadingConversation')"
            :retry-label="t('common.retry')"
            @load="loadOlderMessages"
          />
          <LoadingSkeletonBoundary
            :loading="!composingNew && currentMessages?.status === 'loading'"
          >
            <template #skeleton>
              <ConversationSkeleton :label="t('messages.loadingConversation')" />
            </template>
            <StatePanel
              v-if="!composingNew && currentMessages?.status === 'forbidden'"
              state="forbidden"
              :title="t('messages.conversationForbidden')"
              :detail="currentMessages.error"
            />
            <StatePanel
              v-else-if="!composingNew && currentMessages?.status === 'error'"
              state="error"
              :title="t('messages.conversationLoadFailed')"
              :detail="currentMessages.error"
              retryable
              @retry="selectedThread && openThread(selectedThread)"
            />
            <StatePanel
              v-else-if="!composingNew && currentMessages?.status === 'ready' && currentMessages.data.length === 0"
              state="empty"
              :title="t('messages.conversationEmpty')"
            />
            <div v-else-if="!composingNew" class="message-stack">
            <div
              v-for="message in currentMessages?.data || []"
              :key="message.id"
              v-search-target
              class="message-row"
              :class="[
                `message-row--${message.direction}`,
                { 'is-arriving': recentIncomingMessageIDs[message.id], 'is-search-match': focusID === message.id }
              ]"
            >
              <div class="message-bubble">
                <p data-sms-original tabindex="-1">{{ message.content }}</p>
                <div v-if="message.direction === 'incoming' && analyzeSms(message.content).code" class="homesim-bubble-code">
                  <SmsCodeButton :code="analyzeSms(message.content).code" :content="message.content" :timestamp="message.timestamp" show-code />
                </div>
                <span>
                  {{ groupedPhone(message.peer) }} · <time :datetime="message.timestamp">{{ messageTime(message.timestamp) }}</time>
                  <template v-if="homeTime(message.timestamp, copy.beijing)"> · {{ homeTime(message.timestamp, copy.beijing) }}</template>
                  <template
                    v-if="
                      message.direction === 'outgoing' &&
                      statusLabel(message.delivery_status)
                    "
                  >
                    · {{ statusLabel(message.delivery_status) }}
                  </template>
                  <FollowupShortcut v-if="/^[1-9][0-9]*$/.test(message.id)" kind="message" :source-id="message.id" />
                </span>
                <SmsEvidence v-if="/^[1-9][0-9]*$/.test(message.id)" :message="message" />
                <template v-if="message.line_id === selectedThread?.line_id && message.peer === selectedThread.peer">
                  <SmsAssistant v-if="message.direction === 'incoming'" :message="message" />
                  <AiTranslation v-if="canTranslateSms(message.line_id, message.content)"
                    :line-id="message.line_id" :text="message.content" kind="sms" />
                </template>
              </div>
            </div>
            </div>
            <div v-else class="new-message-empty">
            <MessageSquarePlus :size="30" />
            <strong>{{ t('dashboard.newMessage') }}</strong>
            <button
              v-if="existingRecipientThread"
              class="existing-thread-button"
              type="button"
              @click="viewExistingRecipientThread"
            >
              {{ t('messages.viewExistingConversation') }}
            </button>
            </div>
          </LoadingSkeletonBoundary>
          <div ref="messagesEnd" />
        </div>

        <footer v-if="!selectedThreadIsOneWay" class="message-composer">
          <DialRuleNotice v-if="composingNew && newRecipient.trim() && (smsRoute.issue.value || smsRoute.rule.value.match)"
            :issue="smsRoute.issue.value" :rule="smsRoute.rule.value" :selected="activeLineID"
            :blocked="smsRoute.blocked.value" @confirm="smsRoute.confirm" />
          <div class="composer-row">
            <textarea
              ref="composerInput"
              v-model="draft"
              rows="1"
              :aria-label="t('messages.enterMessage')"
              :placeholder="t('messages.enterMessage')"
              :disabled="Boolean(messageWriteUnavailable)"
              @input="resizeComposer"
              @keydown="handleComposerKeydown"
            />
            <button type="button" class="icon-button schedule-control" :disabled="Boolean(sendDisabledReason || dispatch) || sending"
              :title="sendDisabledReason || dispatchWarning || copy.schedule" :aria-label="copy.schedule" @click="openSchedule">
              <CalendarClock :size="19" />
            </button>
            <button
              class="send-button"
              type="button"
              :disabled="Boolean(sendDisabledReason || dispatch) || sending"
              :aria-label="t('messages.send')"
              :title="sendDisabledReason || dispatchWarning || t('messages.send')"
              @click="submit"
            >
              <LoaderCircle v-if="sending" class="spin" :size="19" />
              <Send v-else :size="19" />
            </button>
          </div>
          <div v-if="draft.trim() && !embedded" class="draft-status">
            <span>{{ copy.draftHint }} · {{ [...draft.trim()].length }} / 1600</span>
            <button class="text-button" type="button" :disabled="sending" @click="draft = ''">{{ copy.clearDraft }}</button>
          </div>
          <p v-if="messageWriteUnavailable" class="unavailable-note">
            {{ messageWriteUnavailable }}
          </p>
          <div v-else-if="changedSIM" class="sms-guard" role="alert">
            <strong>{{ sendCopy.changed }}</strong>
            <button type="button" class="secondary-button" :disabled="!hasSIMIdentity(activeLine) || sending" @click="retarget(true)">
              {{ sendCopy.accept }}
            </button>
          </div>
          <div v-else-if="smsGuardBlocked" class="sms-guard" role="alert">
            <strong>{{ t('homesim.fraudGuard.smsTitle') }}</strong>
            <p>{{ t('homesim.fraudGuard.smsBody') }}</p>
            <p>{{ t('homesim.fraudGuard.smsDetail') }}</p>
            <p class="sms-guard__hint">{{ t('homesim.fraudGuard.unlockHint') }}</p>
            <button type="button" class="secondary-button" @click="smsGuardBlocked = false">
              {{ t('homesim.fraudGuard.ack') }}
            </button>
          </div>
          <SmsSendReview
            v-else-if="dispatch?.state === 'uncertain'"
            :key="dispatch.id"
            :attempt="dispatch"
            :blocked="sendDisabledReason || (lineIdentityChanged(dispatch.identity, activeLine) ? sendCopy.changed : '')"
            @retry="reviewSend(dispatch, true)"
            @release="reviewSend(dispatch, false)"
          />
          <p v-else-if="dispatch" class="unavailable-note" role="status">{{ dispatchWarning }}</p>
          <p v-else-if="sendError" class="field-error" role="alert">{{ sendError }}</p>
          <p v-else-if="sendDisabledReason && (offlineSendingLine || draft.trim())" class="unavailable-note" role="status">{{ sendDisabledReason }}</p>
        </footer>
        <footer v-else class="message-composer message-composer--readonly">
          <p class="unavailable-note">{{ t('messages.senderDoesNotAcceptReplies') }}</p>
        </footer>

        <template #empty>
          <LoadingSkeletonBoundary :loading="initialLoading">
            <template #skeleton>
              <ConversationSkeleton :label="t('messages.loading')" framed />
            </template>
            <CommunicationStart :title="t('messages.selectConversation')"
              :stats="threadsResource.status === 'ready' && !threadsPagination.hasMore ? [
                { label: t('shell.messages'), value: filteredThreads.length },
                { label: t('messages.unread'), value: filteredThreads.filter(thread => threadIsUnread(thread)).length },
                { label: t('common.favorite'), value: filteredThreads.filter(thread => thread.favorite).length }
              ] : undefined">
              <template #icon><MessageSquarePlus :size="29" /></template>
              <button type="button" class="primary-button" :title="messageWriteUnavailable || t('dashboard.newMessage')" :disabled="Boolean(messageWriteUnavailable)" @click="startMessage">
                <MessageSquarePlus :size="17" />{{ t('dashboard.newMessage') }}
              </button>
              <RouterLink to="/communication/forwarding" class="secondary-button">
                <Send :size="16" />{{ t('homesim.forwarder.title') }}
              </RouterLink>
            </CommunicationStart>
          </LoadingSkeletonBoundary>
        </template>
      </WorkspaceDetailPane>
      <aside
        v-if="!embedded && selectedThread && !composingNew"
        class="thread-context"
        aria-labelledby="thread-context-title"
      >
        <h2 id="thread-context-title">{{ t('workspaceRedesign.conversationInfo') }}</h2>
        <dl v-if="selectedThread && !composingNew">
          <div><dt>{{ t('shell.contacts') }}</dt><dd>{{ displayNameForThread(selectedThread) }}</dd></div>
          <div>
            <dt>{{ t('lines.line') }}</dt>
            <dd><LineTag :line="lineTagLine(lineForThread(selectedThread), selectedThread.line_id)" :fallback="threadLineFallback(selectedThread)" /></dd>
          </div>
          <div>
            <dt>{{ t('workspaceRedesign.lastMessage') }}</dt>
            <dd><time :datetime="selectedThread.last_timestamp">{{ formatRelativeDate(selectedThread.last_timestamp) }}</time></dd>
          </div>
        </dl>
        <RouterLink v-if="selectedThread && !composingNew && activeContact" class="secondary-button" :to="{ name: 'contacts', params: { contactId: activeContact.id } }">
          {{ t('shell.contacts') }}
        </RouterLink>
      </aside>
    </template>
  </WorkspaceMasterDetail>
  <SmsLibrary v-if="library" :key="library" :lines="lines" :initial="library" :line="lineFilterKey"
    :paused="!!returningToLibrary" :brands="brandLookup" :brand-problem="brandProblem"
    @groups="updateGroups" @close="closeLibrary" @open="locateSMS"/>
</template>

<style scoped>
.library-return { align-self: flex-start; margin: 6px 14px; flex: none; }
.message-library-button{border:1px solid var(--accent-border);cursor:pointer;display:inline-flex;gap:4px;align-items:center;font-size:.8rem;white-space:nowrap;color:var(--accent-strong);min-height:32px;border-radius:9px;background:var(--accent-soft);padding:4px 8px}
.message-row.is-search-match .message-bubble { outline: 2px solid var(--accent); outline-offset: 3px; }
.focus-status { text-align: center; color: var(--muted); font-size: .82rem; }
.schedule-control { flex: 0 0 36px; width: 36px; height: 36px; border-radius: var(--radius-control); }
.composer-row .schedule-control { align-self: center; color: var(--accent-strong); background: var(--accent-soft); }
.composer-row textarea { min-width: 0; }
.draft-status { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 4px; margin-top: 6px; font-size: .76rem; color: var(--muted); }
.draft-status .text-button { font-size: inherit; padding: 3px 0; }
@media (max-width: 560px) {
  .messages-workspace .message-composer { padding: 10px; }
  .messages-workspace .composer-row { gap: 6px; }
}
:global(.route-view:has(> .messages-workspace)) {
  container: messages / inline-size;
}

.messages-workspace:not(.is-embedded) {
  grid-template-rows: auto minmax(0, 1fr);
}

.message-codes-pane {
  display: flex;
  grid-area: 1 / 1;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
  background: var(--surface-subtle);
  border-bottom: 1px solid var(--border);
}
.message-codes-pane:empty { display: none; }
.messages-workspace > :deep(.list-pane) { grid-area: 2 / 1; }
.messages-workspace:not(.is-embedded) > .conversation-pane { grid-area: 1 / 2 / span 2; }
.homesim-signature-filter {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1.15fr);
  gap: 6px;
  padding: 6px 12px;
}
.homesim-signature-filter > :only-child,
.homesim-signature-filter > small { grid-column: 1 / -1; margin: 0; }
.homesim-signature-filter :deep(.select-control__trigger) { gap: 4px; padding-inline: 8px; }
.homesim-signature-filter :deep(.select-control__options) {
  max-height: min(320px, var(--sms-options-height, 30dvh));
  min-width: 180px;
}
.homesim-signature-filter > :nth-child(2) :deep(.select-control__options) { left: auto; }
.message-row--outgoing .message-bubble > span { color: inherit; opacity: .92; }

.thread-context { display: none; }


@container messages (width >= 1110px) {
  .messages-workspace:not(.is-embedded):has(> .thread-context) {
    grid-template-columns: var(--inbox-width) minmax(0, 1fr) clamp(194px, 18%, 260px);
  }
  .thread-context { grid-area: 1 / 3 / span 2; }
  .conversation-pane :deep(.messages-scroll) { padding-inline: clamp(16px, 3vw, 40px); }
  .conversation-pane .message-bubble { max-width: min(86%, 620px); }
  .thread-context {
    display: block;
    min-width: 0;
    overflow-y: auto;
    border-inline-start: 1px solid var(--border);
    background: var(--surface);
  }
  .thread-context h2 {
    display: flex;
    align-items: center;
    min-height: 60px;
    padding-inline: 16px;
    border-bottom: 1px solid var(--border);
    font-size: 1rem;
  }
  .thread-context dl { display: grid; gap: 14px; margin: 16px; padding: 12px; border: 1px solid var(--border); border-radius: var(--radius-md); background: var(--surface-subtle); }
  .thread-context dt { color: var(--muted); font-size: .75rem; }
  .thread-context dd { margin: 3px 0 0; overflow-wrap: anywhere; }
  .thread-context .secondary-button { margin-inline: 16px; }
}

@container (width < 540px) {
  .conversation-pane :deep(.contact-number-actions.is-compact .secondary-button) {
    width: var(--detail-action-size);
    min-width: var(--detail-action-size);
    padding: 0;
  }
  .conversation-pane :deep(.contact-number-actions.is-compact .contact-number-action__label) { display: none; }
}

@media (max-width: 860px) {
  .messages-workspace:not(.is-embedded) > .conversation-pane { grid-area: 1 / 1 / span 2; }
  .messages-workspace.has-selection:not(.is-batch-selecting) .message-codes-pane { display: none; }
}
.messages-workspace.is-embedded {
  grid-template-columns: minmax(0, 1fr);
}

.existing-thread-button {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 7px;
  font-weight: 700;
}

.message-list-empty {
  display: flex;
  min-height: 220px;
  flex: 1;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
}

.message-list-empty :deep(.state-panel) {
  min-height: auto;
  flex: 0 0 auto;
}

.message-composer--readonly .unavailable-note {
  margin: 0;
  text-align: center;
}

.message-row.is-arriving {
  animation: incoming-message calc(var(--motion-slow) * 2) var(--ease-standard);
}

@keyframes incoming-message {
  from {
    opacity: 0;
    transform: translateY(var(--space-2));
  }
}

@media (prefers-reduced-motion: reduce) {
  .message-row.is-arriving {
    animation: none;
  }
}

@media (max-width: 860px) {
  .mobile-compose-cancel {
    display: none;
  }
}

.conversation-recipient {
  display: grid;
  min-width: 0;
  grid-template-columns: minmax(0, 1fr) auto;
  align-items: center;
  gap: 8px;
}

.conversation-recipient :deep(.suggest-input) {
  min-width: 0;
}

.conversation-recipient > small {
  grid-column: 1 / -1;
  margin-top: -2px;
}

.conversation-recipient > .unavailable-note {
  grid-column: 1 / -1;
}

.existing-thread-button {
  min-height: 34px;
  padding: 0 12px;
  color: var(--accent-strong);
  background: var(--surface);
  border: 1px solid var(--accent);
  border-radius: var(--radius-sm);
}

.message-read-error {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin: 0 0 14px;
  padding: 10px 12px;
  color: var(--danger);
  font-size: 13px;
  background: var(--danger-soft);
  border: 1px solid var(--danger-border);
  border-radius: var(--radius-md);
}

.message-read-error button {
  flex: 0 0 auto;
  color: var(--danger);
  font-weight: 700;
}

.pane-error {
  margin: 0 16px 8px;
}

@media (max-width: 1100px) {
  .desktop-delete-action {
    display: none;
  }
}

/* The guard is an explanation, not an error: it reads as a notice rather than
   a failure, because nothing went wrong -- the software did what it is for. */
.sms-guard {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 12px 14px;
  border: 1px solid var(--border);
  border-radius: var(--radius-card);
  background: var(--surface-subtle);
  font-size: 12px;
}

.sms-guard strong {
  color: var(--text);
  font-size: 13px;
}

.sms-guard p {
  margin: 0;
  color: var(--muted);
  line-height: 1.5;
}

.sms-guard__hint {
  padding-top: 6px;
  border-top: 1px solid var(--border);
}

.sms-guard button {
  align-self: flex-start;
  margin-top: 4px;
}
</style>
