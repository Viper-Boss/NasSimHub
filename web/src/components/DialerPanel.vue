<script setup lang="ts">
import { computed, defineAsyncComponent, effectScope, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, useId, watch } from 'vue'
import { useAdvancedI18n as useI18n } from '../i18n/useAdvancedI18n'
import {
  Circle,
  Delete,
  LoaderCircle,
  Minus,
  Phone,
  X
} from '@lucide/vue'
import {
  callState,
  dial,
  lineHasActiveCall,
  occupiedLineIDs as collectOccupiedLineIDs,
  showActiveCallForLine
} from '../state/call'
import {
  closeDialer,
  minimizeCallSurface,
  openDialer,
  showCallSurface,
  uiState
} from '../state/ui'
import {
  dialerRecordingState,
  rememberCallRecordingPreference,
  resetDialerRecording,
  setDialerRecording
} from '../state/recording'
import {
  bootstrapResource,
  capabilityReason,
  contactsResource,
  lineCanPlaceVoiceCall,
  lineKey,
  loadContacts
} from '../state/workspace'
import {
  lineNeedsConfirmation,
  lineSelectionState,
  offlineLineRecord,
  resolveLineChoice,
  selectLine
} from '../state/lineSelection'
import type { LineSummary } from '../api/types'
import { unlockCallGuard } from '../api/client'
import { loadRedialNumber, redialNumbers } from '../state/redial'
import { redialLabel } from '../i18n/redialCopy'
import { dialLineReview } from '../i18n/dialLineReview'
import type { useDialRules } from '../state/dialRules'
import { normalizeDialTarget } from '../utils/dialTarget'
import { hasSIMIdentity, lineIdentityChanged, lineIdentitySnapshot, type LineIdentity } from '../utils/lineIdentity'
import { isVoiceServiceReady } from '../utils/operatorNetwork'
import { phoneDestination } from '../utils/format'
import { phoneKeypad } from '../utils/phoneKeypad'
import BaseAvatar from './BaseAvatar.vue'
import ContactSuggestInput from './ContactSuggestInput.vue'
import CallSurface from './CallSurface.vue'
import LineSelector from './LineSelector.vue'
import { matchHiddenCommand, runHiddenCommand } from '../state/hiddenCommands'
import { showFeedback } from '../state/feedback'

const { t, locale } = useI18n()
const props = withDefaults(
  defineProps<{
    permanent?: boolean
    nonModal?: boolean
  }>(),
  {
    permanent: false,
    nonModal: false
  }
)

const number = ref('')
const contactLabel = ref('')
const selectedLineId = ref('')
const selectedContactPreferredLineID = ref('')
const inputAutofocus = ref(false)
const draftContextLineKey = ref('')
const lineSelectionOverridden = ref(false)
const draftIdentity = ref<LineIdentity>()
const lineReview = ref<'' | 'missing' | 'changed'>('')
const numberFocused = ref(false)
const numberTouched = ref(false)
const validationAttempted = ref(false)
const panelRef = ref<HTMLElement>()
const validationMessageId = `dialer-validation-${useId()}`
let resettingDraft = false
let zeroHoldTimer: number | undefined
let zeroPointerId: number | undefined
let zeroLongPressTriggered = false
let callReturnFocus: HTMLElement | null = null
let dialerReturnFocus: HTMLElement | null = null

const zeroLongPressDelay = 500

// The hidden commands. Phones have no keyboard, so the dial pad carries the
// same phrases the page-wide listener does -- and it is the ONLY route for the
// fraud-guard unlock below, which changes what the gateway does rather than
// what this browser shows.
//
// The reveals themselves live in state/hiddenCommands.ts: one list, one way to
// match, one confirmation through the app's feedback surface. What used to be
// here was four branches that had drifted apart, one of which could never fire
// because `editNumber` swallowed its word first.
let guardUnlockAttempted = false
watch(number, value => {
  const entry = value.trim().toLowerCase()
  // Typing "unlock" lifts the anti-fraud daily distinct-number dial limit.
  if (entry === 'unlock' && !guardUnlockAttempted) {
    guardUnlockAttempted = true
    unlockCallGuard()
      .then(() => { showFeedback(t('homesim.fraudGuard.unlocked')) })
      .catch(() => { guardUnlockAttempted = false })
    return
  }
  const command = matchHiddenCommand(entry)
  if (command) runHiddenCommand(command)
})

function dismissFraudGuard(): void {
  callState.fraudGuard = false
}

const LineSuggestion = defineAsyncComponent(() => import('./LineSuggestion.vue'))
const DialRuleNotice = defineAsyncComponent(() => import('./DialRuleNotice.vue'))
// Callbacks carry their original line and never inherit a prefix rule.
const ruleActive = computed(() => Boolean(number.value.trim() && !draftContextLineKey.value))
// DialerPanel is part of the app shell. Load the rule engine on demand,
// retaining its watchers in this component's lifecycle. Fail closed.
const routeScope = effectScope()
const routing = shallowRef<ReturnType<typeof useDialRules>>()
const unavailable = ref(false)
watch(ruleActive, async active => {
  if (!active || routing.value) return
  unavailable.value = false
  try {
    const module = await import('../state/dialRules')
    if (routeScope.active && !routing.value) {
      routing.value = routeScope.run(() => module.useDialRules(
        number, selectedContactPreferredLineID, ruleActive, selectedLineId
      ))
    }
  } catch { unavailable.value = true }
})
const rule = computed(() => routing.value?.rule.value || { id: '', match: '' })
const issue = computed(() => routing.value?.issue.value ?? (unavailable.value ? 'error' : 'loading'))
const blocked = computed(() => ruleActive.value && (routing.value?.blocked.value ?? true))
function confirmRule() { routing.value?.confirm() }
const lines = computed(() => bootstrapResource.data?.lines || [])
const voiceCallingAvailable = computed(
  () =>
    bootstrapResource.data?.capabilities.dial === true &&
    bootstrapResource.data?.capabilities.webrtc_audio === true
)
function voiceRestricted(line: LineSummary): boolean {
  return Boolean(
    line.module_only || line.emergency_only ||
    (line.radio_desired_enabled_known && !line.radio_desired_enabled) ||
    (line.trust_notice?.enforced && !line.trust_notice.outgoing_allowed) ||
    (line.registration_state_known && line.registration_state !== 'registered' && !isVoiceServiceReady(line)) ||
    ['failed', 'locked', 'disabled', 'disabling', 'searching', 'offline'].includes(line.state || '')
  )
}
const dialLines = computed(() =>
  voiceCallingAvailable.value
    ? lines.value.filter(lineCanPlaceVoiceCall).filter(line => !voiceRestricted(line))
    : []
)
const occupiedLineIDs = computed(() =>
  collectOccupiedLineIDs()
)
const occupiedLineCount = computed(() => occupiedLineIDs.value.size)
const unavailableDialLineIDs = computed(() =>
  lines.value
    .filter(
      line =>
        !voiceCallingAvailable.value || !lineCanPlaceVoiceCall(line) || voiceRestricted(line)
    )
    .map(lineKey)
)
const activeCallPresent = computed(() => Boolean(callState.session || callState.pendingDial))
const showingCall = computed(
  () => activeCallPresent.value && !uiState.callMinimized
)
const showLineSwitcher = computed(
  () =>
    !showingCall.value || (!callState.pendingDial && callState.session?.control_state === 'occupied')
)
const lineSwitcherID = computed({
  get: () =>
    (showingCall.value || callState.owned)
      ? callState.pendingDial?.lineID || callState.session?.line_id || selectedLineId.value
      : lineReview.value && !selectedOfflineLine.value ? '' : selectedLineId.value,
  set: (lineID: string) => {
    if (callState.owned) return
    if (lineHasActiveCall(lineID)) {
      showActiveCallForLine(lineID)
      return
    }
    const line = dialLines.value.find(candidate => lineKey(candidate) === lineID)
    if (!line) return
    selectedLineId.value = lineID
    draftIdentity.value = lineIdentitySnapshot(line)
    lineReview.value = ''
    lineSelectionOverridden.value = true
    // Choosing a line here chooses it everywhere: the top bar and the message
    // composer read the same selection.
    selectLine(lineID)
    if (showingCall.value) openDialer('', '', lineID)
  }
})
const callSurfaceVisible = computed(() => showingCall.value)
const defaultLineID = computed(
  () => bootstrapResource.data?.line_settings.default_line_id || ''
)
const selectedLine = computed(() =>
  dialLines.value.find(line => lineKey(line) === selectedLineId.value)
)
const liveDraftLine = computed(() =>
  lines.value.find(line => lineKey(line) === selectedLineId.value)
)
// The draft's line when its device has gone offline. The draft keeps it: the
// selector lists it as selected and unavailable, and the call button says why
// it is disabled. Nothing here moves the draft to a line that happens to be up.
const selectedOfflineLine = computed(() => offlineLineRecord(selectedLineId.value))
// Keep a snapshot even when the device disappears. If we had no verifiable
// SIM identity, a reconnect on the same port needs an explicit user choice.
watch(
  () => [selectedLineId.value, lineIdentitySnapshot(liveDraftLine.value)] as const,
  ([id, identity], [previousID]) => {
    if (!id || id !== previousID || lineReview.value) return
    if (lineIdentityChanged(draftIdentity.value, identity) ||
        (!identity && !hasSIMIdentity(draftIdentity.value))) {
      lineReview.value = 'changed'
    } else if (identity) {
      draftIdentity.value = identity
    }
  },
  { flush: 'sync' }
)
const selectedLineBusy = computed(() =>
  selectedLine.value
    ? occupiedLineIDs.value.has(lineKey(selectedLine.value))
    : false
)
const dialUnavailable = computed(() => capabilityReason('dial'))
const activeCallUnavailable = computed(() => {
  return callState.owned ? t('dialer.activeCall') : ''
})
// Do not retrieve or expose a previous SIM's last number while the line is
// missing, offline or awaiting confirmation. A filled callback needs no read.
const redialLineID = computed(() =>
  !number.value.trim() && !lineReview.value && selectedLine.value ? selectedLineId.value : ''
)
const redialNumber = computed(() => redialLineID.value ? redialNumbers[redialLineID.value] || '' : '')
const redialAvailable = computed(() => Boolean(redialNumber.value))
const callButtonLabel = computed(() => redialAvailable.value ? redialLabel(locale.value) : t('calls.dial'))
const callButtonTitle = computed(() => redialAvailable.value ? `${callButtonLabel.value} ${redialNumber.value}` : callButtonLabel.value)
const dialTarget = computed(() => normalizeDialTarget(number.value.trim() || redialNumber.value))
const validationError = computed(() => {
  switch (dialTarget.value.error) {
    case 'too_long':
      return t('dialer.numberTooLong')
    case 'invalid_character':
      return t('dialer.useDialableCharacters')
    case 'invalid_length':
      return t('dialer.enterDialableNumber')
    default:
      return ''
  }
})
const validationVisible = computed(
  () =>
    Boolean(validationError.value) &&
    (validationAttempted.value || (numberTouched.value && !numberFocused.value))
)
const callUnavailableReason = computed(
  () =>
    activeCallUnavailable.value ||
    // Before "no lines": when the draft's line is the only one and its device
    // is offline, the reason is that device, not an empty system.
    (selectedOfflineLine.value ? t('lines.deviceOfflineNoSwitch') : '') ||
    (lineReview.value ? dialLineReview(locale.value, lineReview.value) : '') ||
    (lineIdentityChanged(draftIdentity.value, liveDraftLine.value)
      ? dialLineReview(locale.value, 'changed')
      : '') ||
    dialUnavailable.value ||
    (dialLines.value.length === 0 ? t('dialer.noLines') : '') ||
    (!selectedLineId.value ? t('dialer.selectLine') : '') ||
    (selectedLineBusy.value ? t('calls.lineInUse') : '') ||
    (blocked.value ? t('dialer.selectLine') : '') ||
    (!lineCanPlaceVoiceCall(selectedLine.value)
      ? t('dialer.selectedLineUnsupported')
      : '')
)
const disabledReason = computed(
  () =>
    callUnavailableReason.value ||
    validationError.value ||
    (!dialTarget.value.original ? t('dialer.enterNumber') : '')
)
const callButtonDisabled = computed(
  () =>
    callState.busy ||
    Boolean(callUnavailableReason.value) ||
    !dialTarget.value.original
)
function focusNumber(): void {
  inputAutofocus.value = false
  void nextTick(() => {
    inputAutofocus.value = true
  })
}

function syncResolvedLine(force = false): void {
  // Capability, occupancy and the live catalog can all change while the user
  // is typing. None of them gives permission to move the draft to a new SIM.
  if (!force && (lineSelectionOverridden.value || lineReview.value ||
    draftContextLineKey.value || number.value.trim())) return

  const choice = resolveLineChoice('dial', {
    contextKey: draftContextLineKey.value,
    preferredLineID: selectedContactPreferredLineID.value,
    ruleLineID: ruleActive.value ? rule.value.id : '',
    number: number.value,
    requireKnownLine: true
  })
  selectedLineId.value = choice.id
  draftIdentity.value = lineIdentitySnapshot(choice.line ?? selectedOfflineLine.value)
  if (choice.missing || (!choice.id && number.value.trim())) lineReview.value = 'missing'
  else if (lineNeedsConfirmation(choice.id, true) || (choice.offline && !hasSIMIdentity(draftIdentity.value))) {
    lineReview.value = 'changed'
  }
}

function beginDraft(target = '', label = '', focus = false, contextLineKey = '', preference = ''): void {
  resettingDraft = true
  number.value = target
  contactLabel.value = label
  selectedContactPreferredLineID.value = preference
  draftContextLineKey.value = contextLineKey.trim()
  lineSelectionOverridden.value = false
  lineReview.value = ''
  numberTouched.value = false
  validationAttempted.value = false
  syncResolvedLine(true)
  resettingDraft = false
  void resetDialerRecording()
  if (focus) focusNumber()
}

function applyDialRequest(focus: boolean): void {
  const dialImmediately = uiState.dialImmediately
  const revision = uiState.dialRequestRevision
  const requestedLine = uiState.dialLineKey.trim()
  const target = uiState.dialTarget
  uiState.dialImmediately = false
  beginDraft(uiState.dialTarget, uiState.dialLabel, focus, uiState.dialLineKey, uiState.dialPreference)
  if (!dialImmediately) return
  if (!requestedLine) {
    selectedLineId.value = ''
    draftIdentity.value = undefined
    lineReview.value = 'missing'
    return
  }
  if (!target.trim() || callUnavailableReason.value || callState.busy) return
  // A newer request, a close, an edit or a manual switch cancels this
  // one-click action. Never submit whatever happens to be in the next draft.
  void nextTick(() => {
    if (uiState.dialerOpen && panelRef.value && revision === uiState.dialRequestRevision &&
        number.value === target && selectedLineId.value === requestedLine &&
        !lineSelectionOverridden.value && !showingCall.value) void placeCall()
  })
}

watch(
  () => uiState.dialRequestRevision,
  revision => {
    if (revision > 0) applyDialRequest(true)
    void loadContacts()
  }
)

watch(
  () => uiState.dialerOpen,
  (open, previous) => {
    if (open) {
      if (
        !props.permanent &&
        !props.nonModal &&
        !previous &&
        document.activeElement instanceof HTMLElement
      ) {
        dialerReturnFocus = document.activeElement
      }
      focusNumber()
      void loadContacts()
      return
    }
    if (
      previous &&
      !activeCallPresent.value &&
      !props.permanent &&
      !props.nonModal
    ) {
      restoreDialogFocus()
    }
  }
)

watch(
  [callSurfaceVisible, () => props.permanent, () => props.nonModal],
  async (
    [showing, permanent, nonModal],
    [previous, wasPermanent, wasNonModal]
  ) => {
    if (
      showing &&
      !permanent &&
      !nonModal &&
      (!previous || wasPermanent || wasNonModal)
    ) {
      callReturnFocus =
        dialerReturnFocus?.isConnected
          ? dialerReturnFocus
          : document.activeElement instanceof HTMLElement
            ? document.activeElement
            : null
      await nextTick()
      panelRef.value?.focus()
      return
    }
    if (!showing && previous && !nonModal) restoreDialogFocus()
    if (permanent || nonModal) {
      callReturnFocus = null
      dialerReturnFocus = null
    }
  }
)

watch(
  [
    dialLines,
    occupiedLineIDs,
    defaultLineID,
    () => contactsResource.data,
    number,
    () => lineSelectionState.selectedLineID
  ],
  () => syncResolvedLine(),
  { immediate: true }
)

// A number edit or a first rules response may select a default. Never let
// health refreshes or a callback move a draft away from its original line.
watch(() => rule.value.id, (id, previous) => {
  if (!id && !previous) return
  if (ruleActive.value && !lineSelectionOverridden.value && !lineReview.value &&
      !callState.busy && !showingCall.value) syncResolvedLine(true)
})

watch(number, (value, previous) => {
  numberTouched.value = false
  validationAttempted.value = false
  if (resettingDraft || !previous.trim() || value.trim()) return
  contactLabel.value = ''
  void resetDialerRecording()
})

function appendDigit(digit: string): void {
  number.value += digit
  contactLabel.value = ''
  selectedContactPreferredLineID.value = ''
  void import('../state/dtmfAudio').then(m => m.playDTMFTone(digit))
}

function clearZeroHold(): void {
  if (zeroHoldTimer !== undefined) window.clearTimeout(zeroHoldTimer)
  zeroHoldTimer = undefined
}

function startZeroHold(event: PointerEvent): void {
  if (event.pointerType === 'mouse' && event.button !== 0) return

  clearZeroHold()
  zeroPointerId = event.pointerId
  zeroLongPressTriggered = false
  ;(event.currentTarget as HTMLButtonElement).setPointerCapture(event.pointerId)
  zeroHoldTimer = window.setTimeout(() => {
    if (zeroPointerId !== event.pointerId) return
    zeroLongPressTriggered = true
    appendDigit('+')
  }, zeroLongPressDelay)
}

function finishZeroHold(event: PointerEvent): void {
  if (zeroPointerId !== event.pointerId) return

  clearZeroHold()
  if (!zeroLongPressTriggered) appendDigit('0')
  const button = event.currentTarget as HTMLButtonElement
  if (button.hasPointerCapture(event.pointerId)) button.releasePointerCapture(event.pointerId)
  zeroPointerId = undefined
}

function cancelZeroHold(event: PointerEvent): void {
  if (zeroPointerId !== event.pointerId) return
  clearZeroHold()
  zeroPointerId = undefined
  zeroLongPressTriggered = false
}

function handleKeyClick(digit: string, event: MouseEvent): void {
  if (digit === '0') {
    if (event.detail === 0) appendDigit('0')
    return
  }
  appendDigit(digit)
}

function preventZeroContextMenu(digit: string, event: MouseEvent): void {
  if (digit === '0') event.preventDefault()
}

function removeDigit(): void {
  number.value = Array.from(number.value).slice(0, -1).join('')
  contactLabel.value = ''
  selectedContactPreferredLineID.value = ''
}

function editNumber(value: string): void {
  // "wireguard" used to be intercepted here, revealing the advanced-network
  // settings and clearing the field before the watch above could see it -- so
  // the home page's WireGuard traffic card, which is revealed by the same
  // word, could never be unlocked from the dial pad by an administrator. Both
  // halves now belong to one command in state/hiddenCommands.ts, and the entry
  // reaches `number` like any other so that command can fire.
  number.value = value
  contactLabel.value = ''
  selectedContactPreferredLineID.value = ''
}

function chooseContact(suggestion: {
  contact: { display_name: string; preferred_line_id?: string }
  phone: { number: string; normalized_number?: string }
}): void {
  number.value = phoneDestination(suggestion.phone)
  contactLabel.value = suggestion.contact.display_name
  selectedContactPreferredLineID.value = suggestion.contact.preferred_line_id || ''
  numberTouched.value = false
  validationAttempted.value = false
  if (!lineSelectionOverridden.value && !draftContextLineKey.value && !lineReview.value) {
    syncResolvedLine(true)
  }
}

function focusNumberInput(): void {
  numberFocused.value = true
}

function blurNumberInput(): void {
  numberFocused.value = false
  numberTouched.value = true
}

async function placeCall(): Promise<void> {
  validationAttempted.value = true
  if (
    callState.busy ||
    callUnavailableReason.value ||
    !dialTarget.value.original ||
    dialTarget.value.error
  ) {
    return
  }
  if (redialAvailable.value) {
    number.value = redialNumber.value
    numberTouched.value = true
    focusNumber()
    return
  }
  const recordingReady = dialerRecordingState.status === 'ready'
  const recordingEnabled = dialerRecordingState.enabled
  const revision = uiState.dialRequestRevision
  const submittedNumber = number.value
  const submittedLine = selectedLineId.value
  const placed = await dial(
    dialTarget.value.original,
    selectedLineId.value,
    recordingReady ? recordingEnabled : undefined
  )
  if (!placed) return
  if (recordingReady && callState.session) {
    rememberCallRecordingPreference(callState.session.id, recordingEnabled)
  }
  if (revision === uiState.dialRequestRevision && number.value === submittedNumber &&
      selectedLineId.value === submittedLine) beginDraft()
}

function changeRecording(): void {
  setDialerRecording(!dialerRecordingState.enabled)
}

function restoreDialogFocus(): void {
  const target = callReturnFocus?.isConnected
    ? callReturnFocus
    : dialerReturnFocus?.isConnected
      ? dialerReturnFocus
      : null
  callReturnFocus = null
  dialerReturnFocus = null
  target?.focus()
}

function trapCallFocus(event: KeyboardEvent): void {
  if (
    props.permanent ||
    props.nonModal ||
    !callSurfaceVisible.value ||
    event.key !== 'Tab' ||
    !panelRef.value
  ) {
    return
  }

  const focusable = Array.from(
    panelRef.value.querySelectorAll<HTMLElement>(
      'button:not(:disabled), [href], input:not(:disabled), [tabindex]:not([tabindex="-1"])'
    )
  ).filter(element => !element.hidden && element.getClientRects().length > 0)
  if (focusable.length === 0) {
    event.preventDefault()
    panelRef.value.focus()
    return
  }

  const first = focusable[0]
  const last = focusable[focusable.length - 1]
  if (!first || !last) return
  const current = document.activeElement
  if (event.shiftKey && (current === first || current === panelRef.value)) {
    event.preventDefault()
    last.focus()
  } else if (!event.shiftKey && (current === last || current === panelRef.value)) {
    event.preventDefault()
    first.focus()
  }
}

onMounted(() => {
  applyDialRequest(false)
  // Resolve any pending request first so mounting cannot read the wrong SIM's history.
  watch([redialLineID, () => uiState.dialerOpen], ([lineID, open]) => {
    if (lineID && (props.permanent || open)) void loadRedialNumber(lineID)
  }, { immediate: true })
  void loadContacts()
})

onBeforeUnmount(() => {
  clearZeroHold()
  restoreDialogFocus()
})
</script>

<template>
  <Teleport to="body" :disabled="permanent">
    <Transition name="dialer-surface">
      <div
        v-if="permanent || uiState.dialerOpen || callSurfaceVisible"
        :class="[
          permanent ? 'dialer-host dialer-host--permanent' : 'drawer-backdrop',
          {
            'drawer-backdrop--call': !permanent && callSurfaceVisible,
            'drawer-backdrop--nonmodal': !permanent && nonModal
          }
        ]"
        @mousedown.self="
          !permanent && !nonModal && !showingCall && closeDialer()
        "
      >
        <aside
          ref="panelRef"
          class="dialer-panel"
          :class="{
            'dialer-panel--permanent': permanent,
            'dialer-panel--call': showingCall
          }"
          :role="permanent ? undefined : nonModal ? 'complementary' : 'dialog'"
          :aria-modal="!permanent && !nonModal ? true : undefined"
          :aria-label="showingCall ? t('shell.calls') : t('dialer.title')"
          :tabindex="!permanent && !nonModal && callSurfaceVisible ? -1 : undefined"
          @keydown="trapCallFocus"
          @keydown.esc="
            !permanent && (showingCall ? minimizeCallSurface() : closeDialer())
          "
        >
          <header class="tool-header dialer-toolbar">
            <span class="dialer-toolbar__title">
              <h2>{{ showingCall ? t('shell.calls') : t('dialer.title') }}</h2>
              <span class="dialer-status-slot">
                <button
                  v-if="!showingCall && activeCallPresent"
                  class="dialer-active-calls dialer-active-calls--busy"
                  type="button"
                  :title="t('shell.returnToCall')"
                  :aria-label="`${t('shell.returnToCall')} · ${occupiedLineCount}`"
                  @click="showCallSurface"
                >
                  <Phone :size="15" />
                  <span>{{ occupiedLineCount }}</span>
                </button>
                <span
                  v-else-if="occupiedLineCount > 0"
                  class="dialer-active-calls dialer-active-calls--busy dialer-active-calls--static"
                  :aria-label="`${occupiedLineCount} ${t('calls.lineInUse')}`"
                >
                  <Phone :size="15" />
                  <span>{{ occupiedLineCount }}</span>
                </span>
              </span>
            </span>
            <span class="dialer-header-actions">
              <button
                v-if="!permanent"
                class="icon-button"
                type="button"
                :title="showingCall ? t('calls.minimize') : t('common.close')"
                :aria-label="showingCall ? t('calls.minimizeCall') : t('dialer.close')"
                @click="showingCall ? minimizeCallSurface() : closeDialer()"
              >
                <Minus v-if="showingCall" :size="20" />
                <X v-else :size="19" />
              </button>
            </span>
          </header>

          <div v-if="showLineSwitcher" class="dialer-line-switcher">
            <LineSelector
              v-model="lineSwitcherID"
              :lines="lines"
              :placeholder="dialLines.length > 0 ? t('dialer.selectLine') : t('dialer.noLines')"
              :default-line-id="defaultLineID"
              :offline-line="selectedOfflineLine"
              :disabled-values="unavailableDialLineIDs"
              :disabled-value-label="t('dialer.voiceUnavailable')"
              :status-values="[...occupiedLineIDs]"
              :status-value-label="t('calls.lineInUse')"
              :disabled="callState.owned"
              :label="t('dialer.line')"
              :unavailable-label="t('dialer.voiceUnavailable')"
            />
          </div>

          <CallSurface v-if="showingCall" />

          <div v-else class="dialer-panel__body">
            <div class="dialer-panel__scroll">
              <div class="dialer-number-entry">
                <div
                  class="dialer-number-control"
                  :class="{
                    'has-inline-validation': validationVisible,
                    'is-invalid': validationVisible
                  }"
                >
                  <ContactSuggestInput
                    :model-value="number"
                    :contacts="contactsResource.data"
                    :autofocus="inputAutofocus"
                    :invalid="validationVisible"
                    :described-by="validationVisible ? validationMessageId : ''"
                    @update:model-value="editNumber"
                    @select="chooseContact"
                    @submit="placeCall"
                    @focus="focusNumberInput"
                    @blur="blurNumberInput"
                  />
                  <span v-if="number" class="dialer-number-trailing">
                    <!-- The two hints that used to sit here -- one for the
                         fraud-guard unlock, one for NKN, at 5 and 4 seconds --
                         are gone. Every hidden command confirms through the
                         app's feedback surface now, so they read alike and are
                         visible even when the phrase was typed on a page with
                         no dial pad open. -->
                    <span
                      v-if="validationVisible"
                      :id="validationMessageId"
                      class="dialer-inline-validation"
                      role="status"
                      :title="validationError"
                    >
                      <span aria-hidden="true">{{ t('dialer.invalidShort') }}</span>
                      <span class="sr-only">{{ validationError }}</span>
                    </span>
                    <button
                      class="icon-button dialer-backspace-button"
                      type="button"
                      :title="t('dialer.backspace')"
                      :aria-label="t('dialer.backspace')"
                      @mousedown.prevent
                      @click="removeDigit"
                    >
                      <Delete :size="18" />
                    </button>
                  </span>
                </div>
                <div v-if="contactLabel" class="dialer-contact-match">
                  <BaseAvatar :name="contactLabel" size="small" />
                  <span class="dialer-contact-match__copy">
                    <small>{{ t('dialer.matchedContact') }}</small>
                    <strong>{{ contactLabel }}</strong>
                  </span>
                </div>
              </div>

              <DialRuleNotice
                v-if="ruleActive && (issue || rule.match)"
                :issue="issue" :rule="rule" :selected="selectedLine?.id || ''"
                :blocked="blocked" @confirm="confirmRule"
              />
              <LineSuggestion
                v-else-if="!activeCallPresent && !validationAttempted && dialLines.length && number.trim() && !dialTarget.error"
                @choose="lineSwitcherID=$event"
                :lines="dialLines"
                :occupied="occupiedLineIDs"
                :target="dialTarget.normalized"
                :selected="selectedLineId"
              />

              <p v-if="dialerRecordingState.error" class="dialer-recording__error" role="alert">
                {{ dialerRecordingState.error }}
              </p>

              <p v-if="callUnavailableReason" class="unavailable-note" role="status">
                {{ callUnavailableReason }}
              </p>
              <p v-if="callState.error && !callState.fraudGuard" class="field-error">{{ callState.error }}</p>

              <div class="dialer-keypad-stage">
                <div class="keypad" role="group" :aria-label="t('dialer.keypad')">
                  <button
                    v-for="key in phoneKeypad"
                    :key="key.digit"
                    class="keypad__key"
                    :class="{ 'keypad__key--zero': key.digit === '0' }"
                    type="button"
                    :aria-label="key.digit"
                    @click="handleKeyClick(key.digit, $event)"
                    @contextmenu="preventZeroContextMenu(key.digit, $event)"
                    @pointerdown="key.digit === '0' && startZeroHold($event)"
                    @pointerup="key.digit === '0' && finishZeroHold($event)"
                    @pointercancel="key.digit === '0' && cancelZeroHold($event)"
                  >
                    <strong>{{ key.digit }}</strong>
                    <small v-if="key.letters">{{ key.letters }}</small>
                  </button>
                </div>
              </div>
            </div>

            <div class="dialer-primary-actions keypad-action-grid">
              <button
                class="dialer-recording-action keypad-action-item"
                :class="{ 'is-active': dialerRecordingState.enabled }"
                type="button"
                :disabled="dialerRecordingState.status !== 'ready'"
                :title="dialerRecordingState.error || t('dialer.recording')"
                :aria-label="t('dialer.recording')"
                :aria-pressed="dialerRecordingState.enabled"
                @click="changeRecording"
              >
                <span class="dialer-recording-action__icon" aria-hidden="true">
                  <Circle :size="20" fill="currentColor" aria-hidden="true" />
                </span>
                <small>{{ t('calls.record') }}</small>
              </button>
              <span class="dialer-primary-action keypad-action-item">
                <button
                  class="call-button"
                  type="button"
                  :disabled="callButtonDisabled"
                  :title="disabledReason || callButtonTitle"
                  :aria-label="callButtonTitle"
                  @click="placeCall"
                >
                  <LoaderCircle v-if="callState.pendingAction === 'dial'" class="spin" :size="22" />
                  <Phone v-else :size="22" />
                </button>
                <small>{{ callButtonLabel }}</small>
              </span>
            </div>
          </div>
        </aside>
      </div>
    </Transition>

    <div
      v-if="callState.fraudGuard"
      class="guard-overlay"
      role="alertdialog"
      aria-modal="true"
      :aria-label="t('homesim.fraudGuard.title')"
    >
      <div class="guard-overlay__card">
        <h2>{{ t('homesim.fraudGuard.title') }}</h2>
        <p class="guard-overlay__body">{{ t('homesim.fraudGuard.body') }}</p>
        <p class="guard-overlay__detail">{{ t('homesim.fraudGuard.detail') }}</p>
        <button class="guard-overlay__ack" type="button" @click="dismissFraudGuard">
          {{ t('homesim.fraudGuard.ack') }}
        </button>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.dialer-surface-enter-active,
.dialer-surface-leave-active {
  transition: opacity var(--motion-base) var(--ease-standard);
}

.dialer-surface-enter-active .dialer-panel,
.dialer-surface-leave-active .dialer-panel {
  transition:
    opacity var(--motion-base) var(--ease-standard),
    transform var(--motion-slow) var(--ease-emphasized);
}

.dialer-surface-enter-from,
.dialer-surface-leave-to,
.dialer-surface-enter-from .dialer-panel,
.dialer-surface-leave-to .dialer-panel {
  opacity: 0;
}

.dialer-surface-enter-from .dialer-panel,
.dialer-surface-leave-to .dialer-panel {
  transform: translateY(var(--space-2)) scale(0.99);
}

.dialer-host--permanent {
  min-width: 0;
  min-height: 0;
  background: var(--surface);
  border-left: 1px solid var(--border);
}

.dialer-panel--permanent {
  display: flex;
  width: 100%;
  height: 100dvh;
  max-height: none;
  flex-direction: column;
  border: 0;
  border-radius: 0;
  box-shadow: none;
}

.dialer-panel--call {
  display: flex;
  min-height: 0;
  flex-direction: column;
}

.dialer-panel {
  display: flex;
  min-height: 0;
  flex-direction: column;
}

.drawer-backdrop--call {
  z-index: 105;
  align-items: center;
  justify-content: center;
}

.drawer-backdrop--call .dialer-panel--call {
  width: min(420px, calc(100vw - 40px));
  height: min(720px, calc(100dvh - 40px));
  max-height: none;
}

.dialer-header-actions {
  display: flex;
  margin-left: auto;
  align-items: center;
  gap: 3px;
}

.dialer-status-slot {
  display: flex;
  width: 52px;
  align-items: center;
  justify-content: flex-start;
}

.dialer-toolbar__title {
  display: grid;
  width: 104px;
  min-width: 0;
  grid-template-columns: minmax(0, 52px) 52px;
  align-items: center;
}

.dialer-toolbar__title h2 {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dialer-active-calls {
  display: inline-flex;
  min-width: 28px;
  height: 28px;
  align-items: center;
  justify-content: center;
  gap: 4px;
  padding: 0 7px;
  color: var(--accent-strong);
  font: inherit;
  font-size: 12px;
  font-weight: 800;
  background: var(--accent-soft);
  border: 1px solid transparent;
  border-radius: var(--radius-surface);
  cursor: pointer;
}

.dialer-active-calls--static {
  cursor: default;
}

.dialer-active-calls--busy {
  color: var(--danger);
  background: var(--danger-soft);
}

.dialer-toolbar {
  display: flex;
}

.dialer-line-switcher {
  flex: 0 0 auto;
  margin: 16px 20px 0;
  padding-bottom: 13px;
  border-bottom: 1px solid var(--border);
}

.dialer-panel__body {
  display: flex;
  min-height: 0;
  flex: 1;
  flex-direction: column;
  padding: 0;
  overflow: hidden;
}

.dialer-panel__scroll {
  display: flex;
  min-height: 0;
  flex: 1;
  flex-direction: column;
  padding: 0 20px 14px;
  overflow-y: auto;
}

.dialer-number-entry {
  position: relative;
  padding: 14px 0 8px;
}

.dialer-number-control {
  position: relative;
}

.dialer-number-entry :deep(.suggest-input__field) {
  height: 68px;
  justify-content: center;
  padding: 0 50px;
  color: var(--muted);
  background: transparent;
  border: 0;
  border-bottom: 2px solid var(--border);
  border-radius: 0;
  box-shadow: none;
  transition:
    border-color var(--motion-base) var(--ease-standard),
    background var(--motion-base) var(--ease-standard);
}

.dialer-number-entry :deep(.suggest-input__field:focus-within) {
  color: var(--accent);
  background: rgb(17 120 100 / 4%);
}

.dialer-number-entry :deep(.suggest-input__field > svg) {
  display: none;
}

.dialer-number-entry :deep(.suggest-input__field input) {
  padding: 0;
  color: var(--text);
  font-size: clamp(22px, 2vw, 28px);
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  letter-spacing: 0.035em;
  text-align: center;
}

.dialer-number-entry :deep(.suggest-input__field input:focus-visible) {
  outline: none;
  box-shadow: none;
}

.dialer-number-entry :deep(.suggest-input__field input::placeholder) {
  color: var(--muted);
  font-size: 14px;
  font-weight: 500;
  letter-spacing: 0;
}

.dialer-number-control.has-inline-validation :deep(.suggest-input__field input) {
  padding: 0;
}

.dialer-number-control.is-invalid :deep(.suggest-input__field),
.dialer-number-control.is-invalid :deep(.suggest-input__field:focus-within) {
  border-color: var(--danger);
  box-shadow: 0 0 0 3px rgb(196 53 74 / 11%);
}

.dialer-number-entry :deep(.suggest-menu) {
  max-height: min(220px, 28dvh);
}

.dialer-number-trailing {
  position: absolute;
  z-index: 2;
  top: 50%;
  right: 7px;
  display: inline-flex;
  align-items: center;
  gap: 2px;
  transform: translateY(-50%);
}

.dialer-inline-validation {
  max-width: 52px;
  overflow: hidden;
  color: var(--danger);
  font-size: 11px;
  font-weight: 700;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dialer-number-trailing .dialer-backspace-button {
  width: 38px;
  height: 38px;
  color: var(--muted);
}

.dialer-number-trailing .dialer-backspace-button:hover {
  color: var(--text);
}

.dialer-contact-match {
  display: flex;
  width: fit-content;
  max-width: calc(100% - 16px);
  align-items: center;
  gap: 8px;
  margin: 9px auto 0;
  padding: 5px 11px 5px 6px;
  background: var(--accent-soft);
  border: 1px solid rgb(17 120 100 / 12%);
  border-radius: var(--radius-pill);
}

.dialer-contact-match__copy {
  display: grid;
  min-width: 0;
  line-height: 1.15;
}

.dialer-contact-match__copy small {
  color: var(--muted);
  font-size: 10px;
}

.dialer-contact-match__copy strong {
  overflow: hidden;
  color: var(--text);
  font-size: 13px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.keypad__key {
  touch-action: manipulation;
  user-select: none;
}

.dialer-recording__error {
  margin-top: 7px;
  color: var(--danger);
  font-size: 12px;
}

.dialer-keypad-stage {
  display: flex;
  min-height: 311px;
  flex: 1 0 311px;
  align-items: flex-end;
  justify-content: center;
  padding: 24px 0 12px;
}

.dialer-keypad-stage > .keypad {
  margin: 0;
}

.dialer-primary-actions {
  min-width: 0;
}

.dialer-recording-action {
  grid-column: 1;
  color: var(--muted);
  font-size: 11px;
  background: transparent;
}

.dialer-recording-action__icon {
  display: inline-flex;
  width: var(--keypad-action-secondary-size);
  height: var(--keypad-action-secondary-size);
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 1px;
  color: var(--text);
  background: var(--surface-hover);
  border: 1px solid var(--border);
  border-radius: 50%;
  transition:
    color var(--motion-base) var(--ease-standard),
    background var(--motion-base) var(--ease-standard),
    border-color var(--motion-base) var(--ease-standard);
}

.dialer-recording-action:not(.is-active):hover:not(:disabled)
  .dialer-recording-action__icon {
  background: var(--control-muted);
}

.dialer-recording-action.is-active .dialer-recording-action__icon {
  color: var(--on-accent);
  background: var(--danger);
  border-color: var(--danger);
}

.dialer-recording-action:disabled {
  cursor: not-allowed;
  opacity: 0.5;
}

.dialer-recording-action > small {
  color: inherit;
  font-size: 11px;
  white-space: nowrap;
}

.dialer-primary-action {
  grid-column: 2;
}

.dialer-primary-action .call-button {
  width: var(--keypad-action-primary-size);
  height: var(--keypad-action-primary-size);
  flex-basis: var(--keypad-action-primary-size);
}

.dialer-primary-action small {
  color: var(--muted);
  font-size: 11px;
}

@media (max-height: 760px) {
  .dialer-panel__scroll {
    padding-block: 0 8px;
  }

  .dialer-line-switcher {
    margin-top: 10px;
    padding-bottom: 8px;
  }

  .dialer-line-switcher :deep(.line-selector) {
    gap: 4px;
  }

  .dialer-line-switcher :deep(.line-selector__control) {
    min-height: 52px;
    padding-block: 4px;
  }

  .dialer-line-switcher :deep(.line-identity__icon) {
    width: 32px;
    height: 32px;
  }

  .dialer-number-entry {
    padding: 8px 0 4px;
  }

  .dialer-number-entry :deep(.suggest-input__field) {
    height: 58px;
  }

  .dialer-keypad-stage {
    min-height: 255px;
    flex-basis: 255px;
    padding: 0 0 4px;
  }

  .dialer-keypad-stage .keypad__key {
    width: 56px;
    height: 56px;
    justify-self: center;
  }

  .dialer-primary-actions {
    --keypad-action-primary-size: 56px;
    --keypad-action-secondary-size: 48px;

    min-height: 96px;
    padding-block: 8px 10px;
  }
}

@media (max-width: 1100px) {
  .drawer-backdrop--call {
    padding: 12px;
  }

  .drawer-backdrop--call .dialer-panel--call {
    width: 100%;
    height: calc(100dvh - 24px);
    max-height: none;
  }
}

@media (max-width: 860px) {
  .drawer-backdrop {
    align-items: flex-end;
    justify-content: flex-end;
    padding: 0 0 var(--mobile-nav-height);
  }

  .drawer-backdrop .dialer-panel {
    width: 100%;
    height: min(720px, calc(100dvh - var(--mobile-nav-height) - 8px));
    max-height: calc(100dvh - var(--mobile-nav-height) - 8px);
    border-right: 0;
    border-bottom: 0;
    border-left: 0;
    border-radius: var(--radius-md) 8px 0 0;
  }

  .dialer-surface-enter-from .dialer-panel,
  .dialer-surface-leave-to .dialer-panel {
    transform: translateY(var(--space-3));
  }
}

@media (min-width: 861px) and (max-width: 1479px) {
  .drawer-backdrop--nonmodal {
    z-index: 65;
    align-items: flex-end;
    justify-content: flex-end;
    pointer-events: none;
    background: transparent;
  }

  .drawer-backdrop--nonmodal .dialer-panel {
    pointer-events: auto;
  }

  .drawer-backdrop--nonmodal .dialer-panel--call {
    width: min(420px, calc(100vw - 40px));
    height: min(720px, calc(100dvh - 40px));
    max-height: none;
  }
}

@media (prefers-reduced-motion: reduce) {
  .dialer-surface-enter-active,
  .dialer-surface-leave-active,
  .dialer-surface-enter-active .dialer-panel,
  .dialer-surface-leave-active .dialer-panel {
    transition: none;
  }

  .dialer-surface-enter-from .dialer-panel,
  .dialer-surface-leave-to .dialer-panel {
    transform: none;
  }
}

.guard-overlay {
  position: fixed;
  inset: 0;
  z-index: var(--layer-modal, 60);
  display: grid;
  place-items: center;
  padding: 20px;
  background: rgb(0 0 0 / 55%);
}

.guard-overlay__card {
  display: grid;
  gap: 10px;
  width: min(440px, 100%);
  padding: 22px;
  border: 1px solid var(--border-strong);
  border-radius: var(--radius-surface);
  background: var(--surface);
  box-shadow: var(--shadow-lg);
}

.guard-overlay__card h2 {
  margin: 0;
  font-size: 17px;
  color: var(--danger, #f87171);
}

.guard-overlay__body {
  margin: 0;
  font-size: 14px;
  font-weight: 650;
  line-height: 1.7;
  color: var(--text);
}

.guard-overlay__detail {
  margin: 0;
  font-size: 12.5px;
  line-height: 1.7;
  color: var(--muted);
}

.guard-overlay__ack {
  justify-self: end;
  min-height: 40px;
  padding: 0 18px;
  border: 1px solid var(--border-strong);
  border-radius: var(--radius-control);
  background: var(--surface-hover);
  color: var(--text);
  font-weight: 650;
  cursor: pointer;
}

</style>
