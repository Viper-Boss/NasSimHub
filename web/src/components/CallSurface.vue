<script setup lang="ts">
import {fleetWord} from '../i18n/fleetHealth'
const QualityPanel=defineAsyncComponent(()=>import('./QualityPanel.vue'))
import { computed, defineAsyncComponent, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  AudioLines,
  Circle,
  Grip,
  LoaderCircle,
  Mic,
  MicOff,
  PhoneCall,
  RefreshCw,
  Square,
  Volume2,
  X
} from '@lucide/vue'
import { canRequestHandoff, handoff } from '../state/callHandoff'
const DeskHandoff = defineAsyncComponent(() => import('./DeskHandoff.vue'))
const PhoneControls = defineAsyncComponent(() => import('./PhoneControls.vue'))
import { phoneWords } from '../i18n/phoneWords'
import { PhoneHangup } from './PhoneHangupIcon'
import {
  showActiveCallForLine,
  answerCall as answerSession,
  callState,
  dismissCall,
  hangupCall as hangupSession,
  rejectCall as rejectSession,
  retryActiveCallMedia,
  sendDTMF
} from '../state/call'
import {
  callMediaState,
  resumeCallAudio,
  sendCallTestTone,
  toggleCallMute
} from '../state/callMedia'
import {
  callRecordingState,
  rememberCallRecordingPreference,
  setCallRecordingEnabled
} from '../state/recording'
import type { CallRecordingSegment } from '../api/types'
import {
  bootstrapResource,
  contactForNumber,
  displayPhoneNumber,
  lineForKey,
  lineLabel,
  lineSupports
} from '../state/workspace'
import { knownCallBearerLabel } from '../callBearer'
import { formatDuration } from '../utils/format'
import { phoneKeypad } from '../utils/phoneKeypad'
import CommunicationAvatar from './CommunicationAvatar.vue'
import LineTag from './LineTag.vue'

const { t, locale } = useI18n()
const now = ref(Date.now())
const dtmfOpen = ref(false)
const dtmfDisplay = ref<HTMLOutputElement>()
let timer: number | undefined

// A pending request is presentation only. No call ID/ownership/media is
// invented before the gateway confirms the call.
const pendingDial = computed(() => callState.pendingDial)
const session = computed(() => pendingDial.value ? null : callState.session)
// Read the ID from the rendered control, not a newer reactive selection.
function renderedCall(event: MouseEvent): string {
  return (event.currentTarget as HTMLButtonElement).dataset.callId ?? ''
}
const answerCall = (event: MouseEvent) => answerSession(renderedCall(event))
const rejectCall = (event: MouseEvent) => rejectSession(renderedCall(event))
const hangupCall = (event: MouseEvent) => hangupSession(renderedCall(event))

function queueLabel(id: string, index: number): string {
  const item = lineForKey(id)
  if (!item) return '#' + (index + 1)
  return lineLabel(item)
}
const dtmfDigits = computed(() => callState.dtmfDigits)
const lineID = computed(() => pendingDial.value?.lineID || session.value?.line_id || '')
const line = computed(() => lineForKey(lineID.value))
const remoteNumber = computed(() => pendingDial.value?.number || session.value?.remote_number || '')
const contact = computed(() => remoteNumber.value ? contactForNumber(remoteNumber.value) : undefined)
const presentedNumber = computed(() =>
  remoteNumber.value ? displayPhoneNumber(remoteNumber.value, lineID.value) : ''
)
const contactName = computed(
  () =>
    session.value?.display_name ||
    contact.value?.display_name ||
    presentedNumber.value ||
    t('calls.unknownNumber')
)
const contactNumber = computed(() => {
  const number = presentedNumber.value
  return number && number !== contactName.value ? number : ''
})
const phaseLabel = computed(() => {
  const labels = {
    unknown: t('calls.phaseUnknown'),
    dialing: t('calls.dialing'),
    ringing:
      session.value?.direction === 'incoming'
        ? session.value.control_state === 'owned'
          ? t('calls.connectingCall')
          : t('calls.incoming')
        : t('calls.waitingAnswer'),
    connecting: t('calls.connectingCall'),
    active: t('calls.inCall'),
    ending: t('calls.ending'),
    ended: t('calls.ended'),
    failed: t('calls.failed')
  }
  return pendingDial.value ? t('calls.dialing') : session.value ? labels[session.value.phase] : ''
})
const duration = computed(() => {
  const start = session.value?.active_at
  if (!start) return ''
  const end = session.value?.ended_at ? Date.parse(session.value.ended_at) : now.value
  return formatDuration(Math.max(0, Math.floor((end - Date.parse(start)) / 1000)))
})
const incoming = computed(
  () =>
    session.value?.direction === 'incoming' &&
    session.value.phase === 'ringing' &&
    session.value.control_state === 'available'
)
const terminal = computed(
  () => session.value?.phase === 'ended' || session.value?.phase === 'failed'
)
const occupied = computed(
  () => Boolean(session.value?.control_state === 'occupied' && !terminal.value)
)
const occupiedLabel = computed(() =>
  session.value?.held_by_me ? phoneWords(locale.value).held :
  session.value?.direction === 'incoming'
    ? t('calls.answeredElsewhere')
    : t('calls.lineInUse')
)
const occupiedDescription = computed(() =>
  session.value?.held_by_me ? phoneWords(locale.value).heldHint :
  session.value?.direction === 'incoming'
    ? t('calls.answeredElsewhereDescription')
    : t('calls.lineInUseDescription')
)
const active = computed(() => session.value?.phase === 'active')
const recordingAdjustable = computed(() => {
  const phase = session.value?.phase
  return (
    !occupied.value &&
    (incoming.value || callState.owned) &&
    (phase === 'dialing' ||
      phase === 'ringing' ||
      phase === 'connecting' ||
      phase === 'active')
  )
})
const recordingSegments = computed(() =>
  callRecordingState.callID === session.value?.id
    ? callRecordingState.segments
    : []
)
const activeRecordingSegment = computed(() =>
  recordingSegments.value.find(
    segment =>
      segment.id === callRecordingState.activeSegmentID &&
      segment.status === 'recording'
  )
)
const recordingActive = computed(
  () =>
    callRecordingState.recordingStatus === 'recording' &&
    Boolean(activeRecordingSegment.value)
)
const recordingFailed = computed(
  () => callRecordingState.recordingStatus === 'failed'
)
const recordingControlReady = computed(
  () =>
    callRecordingState.status === 'ready' &&
    callRecordingState.segmentsStatus !== 'loading'
)
const canHangup = computed(() => {
  const phase = session.value?.phase
  return (
    phase === 'unknown' ||
    phase === 'dialing' ||
    phase === 'ringing' ||
    phase === 'connecting' ||
    phase === 'active'
  )
})
const bearerLabel = computed(() => {
  const bearer = session.value?.bearer?.trim().toLocaleLowerCase()
  if (!bearer) return ''
  const knownLabel = knownCallBearerLabel(bearer)
  if (knownLabel) return knownLabel
  if (bearer === 'unknown') return t('calls.bearerUnknown')
  return t('calls.otherBearer')
})
const answerUnavailable = computed(() => {
  if (lineSupports(line.value, 'answer') === false) return t('calls.answerUnsupported')
  if (
    bootstrapResource.data?.capabilities.webrtc_audio !== true ||
    lineSupports(line.value, 'media') !== true
  ) {
    return t('calls.answerAudioUnavailable')
  }
  return ''
})
const rejectUnavailable = computed(() =>
  lineSupports(line.value, 'reject') === false ? t('calls.rejectUnsupported') : ''
)
const hangupUnavailable = computed(() =>
  lineSupports(line.value, 'hangup') === false ? t('calls.hangupUnsupported') : ''
)
const dtmfUnavailable = computed(() =>
  lineSupports(line.value, 'dtmf') === false ? t('calls.dtmfUnsupported') : ''
)
const mediaLabel = computed(() => {
  if (!active.value || !callState.owned) return ''
  if (callMediaState.status === 'unavailable') return t('calls.serverAudioUnavailable')
  if (callMediaState.status === 'requesting') return t('calls.requestingMicrophone')
  if (callMediaState.status === 'connecting') return t('calls.connectingBrowserAudio')
  if (callMediaState.status === 'recovering') return callMediaState.recoveryMessage || t('calls.reconnectingBrowserAudio')
  if (callMediaState.status === 'active') {
    if (callMediaState.recoveryPhase === 'recovered' && callMediaState.recoveryMessage) {
      return callMediaState.recoveryMessage
    }
    return t('calls.browserAudioConnected')
  }
  if (callMediaState.status === 'error' && callMediaState.recoveryMessage) {
    return callMediaState.recoveryMessage
  }
  return ''
})
const mediaControllable = computed(
  () =>
    callMediaState.status === 'connecting' ||
    callMediaState.status === 'recovering' ||
    callMediaState.status === 'active'
)
const showMediaControls = computed(
  () =>
    active.value &&
    callState.owned &&
    !dtmfOpen.value &&
    (mediaControllable.value ||
      callMediaState.playbackBlocked ||
      callMediaState.status === 'error')
)
const recordingLabel = computed(() => {
  if (!active.value || !callState.owned) return ''
  if (recordingActive.value) return t('calls.recordingActive')
  if (callRecordingState.busy || callRecordingState.status === 'initializing') {
    return t('calls.applyingRecording')
  }
  if (recordingFailed.value) return t('calls.recordingFailed')
  if (callRecordingState.enabled) return t('calls.recordingPending')
  return ''
})
const statusError = computed(
  () =>
    callState.error ||
    callState.syncError ||
    callRecordingState.error ||
    callMediaState.error ||
    session.value?.failure_reason ||
    ''
)
const capabilityNotice = computed(() => {
  if (occupied.value) return ''
  const reasons = incoming.value
    ? [answerUnavailable.value, rejectUnavailable.value]
    : canHangup.value
      ? [hangupUnavailable.value]
      : []
  return reasons
    .filter((reason, index) => reason && reasons.indexOf(reason) === index)
    .join(t('common.listSeparator'))
})

function isActiveRecordingSegment(segment: CallRecordingSegment): boolean {
  return recordingActive.value && segment.id === callRecordingState.activeSegmentID
}

function recordingSegmentDuration(segment: CallRecordingSegment): string {
  if (isActiveRecordingSegment(segment) && segment.started_at) {
    const startedAt = Date.parse(segment.started_at)
    if (Number.isFinite(startedAt)) {
      return formatDuration(Math.max(0, Math.floor((now.value - startedAt) / 1000)))
    }
  }
  return formatDuration(segment.duration_seconds)
}

function recordingSegmentStatus(segment: CallRecordingSegment): string {
  switch (segment.status) {
    case 'pending':
      return t('recordings.pending')
    case 'recording':
      return t('recordings.recording')
    case 'failed':
      return t('recordings.failed')
    default:
      return t('recordings.playable')
  }
}

watch(
  () => [session.value?.id, session.value?.phase] as const,
  ([, phase]) => {
    if (phase !== 'active') dtmfOpen.value = false
  }
)

function tone(digit: string): void {
  void import('../state/dtmfAudio').then(m => m.playDTMFTone(digit))
  void nextTick(() => {
    if (dtmfDisplay.value) dtmfDisplay.value.scrollLeft = dtmfDisplay.value.scrollWidth
  })
  void sendDTMF(digit)
}

function toggleRecording(): void {
  if (
    !session.value ||
    callState.busy ||
    callRecordingState.busy ||
    !recordingControlReady.value
  ) {
    return
  }
  if (!active.value) {
    const enabled = !callRecordingState.enabled
    rememberCallRecordingPreference(
      session.value.id,
      enabled
    )
    if (callState.owned) void setCallRecordingEnabled(enabled)
    return
  }
  void setCallRecordingEnabled(!callRecordingState.enabled)
}

onMounted(() => {
  timer = window.setInterval(() => {
    now.value = Date.now()
  }, 1000)
})
onBeforeUnmount(() => {
  if (timer !== undefined) window.clearInterval(timer)
})
</script>

<template>
  <Transition name="call-surface">
    <section v-if="session || pendingDial" class="call-surface" :aria-busy="Boolean(pendingDial)">
      <div class="call-surface__content" :class="{ 'is-dtmf-open': dtmfOpen }">
        <div v-if="!pendingDial && callState.sessions.length>1" class="line-queue" aria-live="polite">
          <button v-for="(other,index) in callState.sessions" :key="other.id" type="button"
            :aria-pressed="session?.id===other.id"
            :disabled="callState.busy || callState.owned || !(canRequestHandoff(other) ||
              (other.held_by_me && session?.held_by_me) ||
              (other.control_state === 'available' && other.direction === 'incoming' && other.phase === 'ringing'))"
            @click="showActiveCallForLine(other.line_id,other.id)">
            {{queueLabel(other.line_id,index)}}
            · {{other.held_by_me ? phoneWords(locale).held : other.phase==='ringing'&&other.direction==='incoming'&&(other.control_state==='available'||other.waiting_for_me)?(fleetWord(locale,'ringing')):(fleetWord(locale,'busy'))}}
          </button>
        </div>
        <PhoneControls v-if="session && !dtmfOpen && (session.phase==='active' || callState.sessions.some(c=>c.held_by_me))"
          :key="session.id" :session="session" />
        <div class="call-surface__identity">
          <CommunicationAvatar
            channel="call"
            :name="contactName"
            :address="presentedNumber"
            :src="contact?.avatar"
            :contact-bound="Boolean(contact)"
            size="large"
          />
          <strong>{{ contactName }}</strong>
          <span v-if="contactNumber">{{ contactNumber }}</span>
          <div class="call-surface__line">
            <LineTag
              v-if="line"
              :line="line"
              :fallback="lineLabel(line)"
            />
            <small v-else>{{ lineID }}</small>
            <small v-if="bearerLabel" class="call-surface__bearer">{{ bearerLabel }}<template v-if="session?.phase === 'active' && session.carrier_codec"> · {{ session.carrier_codec }}</template></small>
          </div>
        </div>

        <div class="call-surface__status">
          <span role="status" aria-live="polite" aria-atomic="true">
            <LoaderCircle v-if="pendingDial" class="spin" :size="18" aria-hidden="true" />
            {{ occupied ? occupiedLabel : phaseLabel }}
          </span>
          <strong v-if="duration" aria-live="off">{{ duration }}</strong>
        </div>

        <div
          v-if="
            occupied ||
            statusError ||
            capabilityNotice ||
            mediaLabel ||
            recordingLabel
          "
          class="call-surface__notices"
        >
          <DeskHandoff v-if="session && occupied && (canRequestHandoff(session) || handoff.id === session.id)"
            :key="session.id" :session="session" :now="now" />
          <p v-else-if="occupied" class="call-surface__media">
            {{ occupiedDescription }}
          </p>
          <p v-if="statusError" class="call-surface__error" role="alert">
            {{ statusError }}
          </p>
          <p
            v-if="capabilityNotice"
            id="call-capability-notice"
            class="call-surface__error"
          >
            {{ capabilityNotice }}
          </p>
          <p v-if="mediaLabel" class="call-surface__media">{{ mediaLabel }}</p>
          <p
            v-if="recordingLabel"
            class="call-surface__recording"
            :class="{
              'is-active': recordingActive,
              'is-failed': recordingFailed
            }"
          >
            <i v-if="recordingActive" aria-hidden="true" />
            {{ recordingLabel }}
          </p>
        </div>

        <div
          v-if="active && callState.owned && recordingSegments.length"
          class="call-surface__recording-segments"
        >
          <header>
            <span><AudioLines :size="14" /> {{ t('recordings.title') }}</span>
            <strong>{{ recordingSegments.length }}</strong>
          </header>
          <ol :aria-label="t('recordings.title')">
            <li
              v-for="segment in recordingSegments"
              :key="segment.id"
              :class="{
                'is-active': isActiveRecordingSegment(segment),
                'is-failed': segment.status === 'failed'
              }"
              :title="
                `${t('recordings.segment', { number: segment.segment_index })} · ${recordingSegmentStatus(segment)}`
              "
            >
              <i v-if="isActiveRecordingSegment(segment)" aria-hidden="true" />
              <span>{{ String(segment.segment_index).padStart(2, '0') }}</span>
              <strong>{{ recordingSegmentDuration(segment) }}</strong>
            </li>
          </ol>
        </div>

        <div
          v-if="showMediaControls"
          class="call-surface__controls"
          role="group"
          :aria-label="t('calls.controls')"
        >
          <button
            v-if="mediaControllable"
            class="call-control"
            :class="{ 'is-active': callMediaState.muted }"
            type="button"
            :title="callMediaState.muted ? t('calls.unmute') : t('calls.mute')"
            :aria-label="
              callMediaState.muted
                ? t('calls.unmuteMicrophone')
                : t('calls.muteMicrophone')
            "
            :aria-pressed="callMediaState.muted"
            @click="toggleCallMute"
          >
            <span class="call-control__icon">
              <MicOff v-if="callMediaState.muted" :size="24" />
              <Mic v-else :size="24" />
            </span>
            <span>{{ callMediaState.muted ? t('calls.unmute') : t('calls.mute') }}</span>
          </button>
          <button
            v-if="callMediaState.playbackBlocked"
            class="call-control"
            type="button"
            :title="t('calls.enableSpeaker')"
            :aria-label="t('calls.enableCallAudio')"
            @click="resumeCallAudio"
          >
            <span class="call-control__icon"><Volume2 :size="24" /></span>
            <span>{{ t('calls.speaker') }}</span>
          </button>
          <button
            v-if="callMediaState.status === 'error'"
            class="call-control"
            type="button"
            :title="t('calls.retryBrowserAudio')"
            :aria-label="t('calls.retryBrowserAudio')"
            @click="retryActiveCallMedia(session)"
          >
            <span class="call-control__icon"><RefreshCw :size="23" /></span>
            <span>{{ t('calls.retryAudio') }}</span>
          </button>
        </div>

        <div v-if="active && callState.owned && callMediaState.status === 'active'" class="call-surface__input-check">
          <QualityPanel compact />
          <small :title="callMediaState.inputDevice">{{ t('calls.remoteMicrophoneLevel') }} · {{ callMediaState.inputLevel }}%</small>
          <meter min="0" max="100" :value="callMediaState.inputLevel" :aria-label="t('calls.remoteMicrophoneLevel')" />
          <small v-if="!callMediaState.inputRunning">{{ t('calls.microphonePaused') }}</small>
          <button class="call-surface__tone-check" type="button" :disabled="callMediaState.muted || callMediaState.testTonePlaying" @click="sendCallTestTone">
            {{ callMediaState.testTonePlaying ? t('calls.sendingTestTone') : t('calls.sendTestTone') }}
          </button>
        </div>
        <Transition name="dtmf">
          <div
            v-if="active && dtmfOpen"
            class="call-surface__dtmf"
            role="group"
            :aria-label="t('calls.keypad')"
          >
            <output
              ref="dtmfDisplay"
              class="call-surface__dtmf-display"
              :aria-label="t('calls.pressedKeys')"
              :title="dtmfDigits"
            >
              {{ dtmfDigits }}
            </output>
            <button
              v-for="key in phoneKeypad"
              :key="key.digit"
              class="keypad__key"
              :class="{ 'keypad__key--zero': key.digit === '0' }"
              type="button"
              :aria-label="t('calls.sendDigit', { digit: key.digit })"
              :disabled="callState.busy"
              @click="tone(key.digit)"
            >
              <strong>{{ key.digit }}</strong>
              <small v-if="key.letters">{{ key.letters }}</small>
            </button>
          </div>
        </Transition>
      </div>

      <div :key="session?.id" class="call-surface__primary-actions keypad-action-grid">
        <button
          v-if="recordingAdjustable"
          class="call-footer-action call-footer-action--recording keypad-action-item"
          :class="{ 'is-active': callRecordingState.enabled }"
          type="button"
          :title="
            callRecordingState.enabled
              ? t('calls.stopRecording')
              : t('calls.startRecording')
          "
          :aria-label="
            callRecordingState.enabled
              ? t('calls.stopCallRecording')
              : t('calls.startCallRecording')
          "
          :aria-pressed="callRecordingState.enabled"
          :disabled="
            callState.busy ||
            callRecordingState.busy ||
            !recordingControlReady
          "
          @click="toggleRecording"
        >
          <span class="call-footer-action__icon" aria-hidden="true">
            <Square v-if="callRecordingState.enabled" :size="20" fill="currentColor" />
            <Circle v-else :size="20" fill="currentColor" />
          </span>
          <small>{{ t('calls.record') }}</small>
        </button>
        <template v-if="incoming">
          <span class="call-primary-action call-primary-action--center keypad-action-item">
            <button
              class="call-button call-button--hangup"
              type="button"
              :title="rejectUnavailable || t('calls.reject')"
              :aria-label="t('calls.reject')"
              :aria-describedby="rejectUnavailable ? 'call-capability-notice' : undefined"
              :disabled="callState.busy || Boolean(rejectUnavailable)"
              :data-call-id="session?.id"
              @click="rejectCall"
            >
              <LoaderCircle v-if="callState.pendingAction === 'reject'" class="spin" :size="25" />
              <PhoneHangup v-else :size="25" />
            </button>
            <small>{{ t('calls.reject') }}</small>
          </span>
          <span class="call-primary-action call-primary-action--end keypad-action-item">
            <button
              class="call-button call-button--answer"
              type="button"
              :title="answerUnavailable || t('calls.answer')"
              :aria-label="t('calls.answer')"
              :aria-describedby="answerUnavailable ? 'call-capability-notice' : undefined"
              :disabled="callState.busy || Boolean(answerUnavailable)"
              :data-call-id="session?.id"
              @click="answerCall"
            >
              <LoaderCircle v-if="callState.pendingAction === 'answer'" class="spin" :size="25" />
              <PhoneCall v-else :size="25" />
            </button>
            <small>{{ t('calls.answer') }}</small>
          </span>
        </template>
        <!-- The hangup button renders whenever the line can hang up, owned or
             not, but stays disabled for a call another client owns: the
             ownership flag can also drop while a live call is still on the
             line (a browser-audio recovery losing the lease, for one), and an
             active call with no visible way to end it reads as the page being
             broken. Disabled-with-a-reason beats a vanished button. -->
        <template v-else-if="canHangup">
          <span class="call-primary-action call-primary-action--center keypad-action-item">
            <button
              class="call-button call-button--hangup"
              type="button"
              :title="hangupUnavailable || (!callState.owned ? t('runtime.callOwnedElsewhere') : t('calls.hangup'))"
              :aria-label="t('calls.hangup')"
              :aria-describedby="hangupUnavailable ? 'call-capability-notice' : undefined"
              :disabled="callState.busy || Boolean(hangupUnavailable) || !callState.owned"
              :data-call-id="session?.id"
              @click="hangupCall"
            >
              <LoaderCircle v-if="callState.pendingAction === 'hangup'" class="spin" :size="25" />
              <PhoneHangup v-else :size="25" />
            </button>
            <small>{{ t('calls.hangup') }}</small>
          </span>
          <button
            v-if="active"
            class="call-footer-action call-footer-action--keypad keypad-action-item"
            :class="{ 'is-active': dtmfOpen }"
            type="button"
            :title="dtmfUnavailable || t('calls.keypad')"
            :aria-label="dtmfOpen ? t('calls.hideKeypad') : t('calls.keypad')"
            :aria-expanded="dtmfOpen"
            :disabled="Boolean(dtmfUnavailable)"
            @click="dtmfOpen = !dtmfOpen"
          >
            <span class="call-footer-action__icon" aria-hidden="true">
              <Grip :size="24" />
            </span>
            <small>{{ t('calls.keypadShort') }}</small>
          </button>
        </template>
        <span
          v-else-if="terminal"
          class="call-primary-action call-primary-action--center keypad-action-item"
        >
          <button
            class="call-button call-button--dismiss"
            type="button"
            :title="t('common.close')"
            :aria-label="t('calls.closeStatus')"
            @click="dismissCall"
          >
            <X :size="25" />
          </button>
          <small>{{ t('common.close') }}</small>
        </span>
      </div>
    </section>
  </Transition>
</template>

<style scoped>
.call-surface__input-check { display: grid; gap: 8px; margin: 12px auto; max-width: 240px; color: var(--text-muted); text-align: center; }
.call-surface__input-check meter { width: 100%; height: 8px; }
.call-surface__tone-check { padding: 8px 12px; border: 1px solid var(--border); border-radius: 12px; color: inherit; background: transparent; cursor: pointer; }
.call-surface__tone-check:disabled { opacity: .5; cursor: default; }

.call-surface {
  display: flex;
  min-height: 0;
  flex: 1;
  flex-direction: column;
  overflow: hidden;
  background: var(--surface);
}

.call-surface__content {
  display: flex;
  min-height: 0;
  flex: 1;
  flex-direction: column;
  align-items: center;
  padding: 28px 20px 18px;
  overflow-y: auto;
}

.call-surface__identity {
  display: flex;
  width: 100%;
  min-width: 0;
  flex-direction: column;
  align-items: center;
  gap: 5px;
  text-align: center;
}

.call-surface__identity :deep(.avatar--large) {
  width: 84px;
  height: 84px;
  margin-bottom: 9px;
  font-size: 23px;
}

.call-surface__identity > strong,
.call-surface__identity > span {
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.call-surface__identity > strong {
  font-size: 22px;
  line-height: 1.2;
}

.call-surface__identity > span {
  color: var(--muted);
  font-size: 14px;
}

.call-surface__line {
  display: flex;
  min-height: 24px;
  align-items: center;
  justify-content: center;
  gap: 7px;
  margin-top: 5px;
}

.call-surface__line > small {
  max-width: 140px;
  overflow: hidden;
  color: var(--muted);
  font-size: 12px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.call-surface__line .call-surface__bearer {
  color: var(--accent-strong);
  font-weight: 650;
}

.call-surface__status {
  display: flex;
  min-height: 54px;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 3px;
  margin-top: 12px;
}

.call-surface__status span {
  color: var(--muted);
  font-size: 14px;
}

.call-surface__status strong {
  font-variant-numeric: tabular-nums;
  font-size: 18px;
}

.call-surface__notices {
  display: flex;
  min-height: 24px;
  flex-wrap: wrap;
  align-items: center;
  justify-content: center;
  gap: 5px 10px;
  margin-top: 4px;
}

.call-surface__notices p {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  margin: 0;
  color: var(--muted);
  font-size: 11px;
  text-align: center;
}

.call-surface__notices .call-surface__error {
  width: 100%;
  justify-content: center;
  color: var(--danger);
}

.call-surface__recording {
  color: var(--muted);
}

.call-surface__recording.is-active {
  color: var(--danger);
  font-weight: 650;
}

.call-surface__recording.is-failed {
  color: var(--danger);
  font-weight: 650;
}

.call-surface__recording i {
  width: 7px;
  height: 7px;
  flex: 0 0 7px;
  background: var(--danger);
  border-radius: 50%;
  box-shadow: 0 0 0 3px var(--danger-soft);
}

.call-surface__recording-segments {
  width: min(100%, 280px);
  margin-top: 12px;
}

.call-surface__recording-segments header {
  display: flex;
  min-height: 24px;
  align-items: center;
  justify-content: space-between;
  color: var(--muted);
  font-size: 11px;
}

.call-surface__recording-segments header span {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}

.call-surface__recording-segments header strong {
  font-variant-numeric: tabular-nums;
}

.call-surface__recording-segments ol {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin: 0;
  padding: 0;
  list-style: none;
}

.call-surface__recording-segments li {
  display: inline-flex;
  min-width: 78px;
  height: 30px;
  align-items: center;
  justify-content: center;
  gap: 6px;
  padding: 0 9px;
  color: var(--muted);
  background: var(--surface-hover);
  border: 1px solid var(--border);
  border-radius: var(--radius-sm);
  font-size: 11px;
  font-variant-numeric: tabular-nums;
}

.call-surface__recording-segments li > span {
  font-weight: 700;
}

.call-surface__recording-segments li > strong {
  color: var(--text);
  font-weight: 650;
}

.call-surface__recording-segments li.is-active {
  color: var(--danger);
  background: var(--danger-soft);
  border-color: color-mix(in srgb, var(--danger) 28%, var(--border));
}

.call-surface__recording-segments li.is-active i {
  width: 6px;
  height: 6px;
  flex: 0 0 6px;
  background: var(--danger);
  border-radius: 50%;
}

.call-surface__recording-segments li.is-failed,
.call-surface__recording-segments li.is-failed > strong {
  color: var(--danger);
}

.call-surface__controls {
  display: flex;
  width: min(100%, 264px);
  min-height: 82px;
  flex-wrap: wrap;
  align-items: start;
  justify-content: center;
  gap: 16px;
  margin-top: auto;
  padding-top: 22px;
}

.call-control {
  display: flex;
  width: 72px;
  min-height: 80px;
  flex-direction: column;
  align-items: center;
  gap: 7px;
  color: var(--muted);
  font-size: 11px;
  background: transparent;
}

.call-control__icon {
  display: inline-grid;
  width: 58px;
  height: 58px;
  place-items: center;
  color: var(--text);
  background: var(--surface-hover);
  border: 1px solid var(--border);
  border-radius: 50%;
  transition:
    color var(--motion-base) var(--ease-standard),
    background var(--motion-base) var(--ease-standard),
    border-color var(--motion-base) var(--ease-standard),
    transform var(--motion-base) var(--ease-standard);
}

.call-control:not(.is-active):hover:not(:disabled) .call-control__icon {
  background: var(--control-muted);
  transform: translateY(-1px);
}

.call-control.is-active .call-control__icon {
  color: var(--on-accent);
  background: var(--accent);
  border-color: var(--accent);
}

.call-surface__dtmf {
  display: grid;
  width: 238px;
  justify-content: space-between;
  gap: 9px;
  margin-top: 18px;
  grid-template-columns: repeat(3, 62px);
  grid-template-rows: 38px repeat(4, 62px);
}

.call-surface__dtmf-display {
  display: block;
  width: 100%;
  min-height: 38px;
  grid-column: 1 / -1;
  overflow-x: auto;
  color: var(--text);
  font-size: 24px;
  font-variant-numeric: tabular-nums;
  font-weight: 600;
  line-height: 38px;
  text-align: center;
  white-space: nowrap;
  scrollbar-width: none;
}

.call-surface__dtmf-display::-webkit-scrollbar {
  display: none;
}

.call-surface__content.is-dtmf-open {
  padding-top: 18px;
  padding-bottom: 26px;
}

.call-surface__content.is-dtmf-open .call-surface__identity :deep(.avatar--large) {
  display: none;
}

.call-surface__content.is-dtmf-open .call-surface__identity > strong {
  font-size: 18px;
}

.call-surface__content.is-dtmf-open .call-surface__status {
  min-height: 42px;
  margin-top: 5px;
}

.call-surface__content.is-dtmf-open .call-surface__dtmf {
  margin-top: auto;
}

.call-surface__primary-actions {
  min-width: 0;
}

.call-primary-action {
  color: var(--muted);
}

.call-primary-action--start {
  grid-column: 1;
}

.call-primary-action--center {
  grid-column: 2;
}

.call-primary-action--end {
  grid-column: 3;
}

.call-primary-action .call-button {
  width: var(--keypad-action-primary-size);
  height: var(--keypad-action-primary-size);
  flex-basis: var(--keypad-action-primary-size);
}

.call-button--answer:disabled {
  color: var(--accent);
  background: var(--accent-soft);
  border: 1px solid rgb(17 120 100 / 24%);
  opacity: 1;
}

.call-primary-action small {
  color: var(--muted);
  font-size: 11px;
}

.call-footer-action {
  color: var(--muted);
  font-size: 11px;
  background: transparent;
}

.call-footer-action--recording {
  grid-column: 1;
}

.call-footer-action--keypad {
  grid-column: 3;
}

.call-footer-action__icon {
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

.call-footer-action:not(.is-active):hover:not(:disabled) .call-footer-action__icon {
  background: var(--control-muted);
}

.call-footer-action--recording.is-active .call-footer-action__icon {
  color: var(--on-accent);
  background: var(--danger);
  border-color: var(--danger);
}

.call-footer-action--keypad.is-active .call-footer-action__icon {
  color: var(--on-accent);
  background: var(--accent);
  border-color: var(--accent);
}

.call-footer-action > small {
  color: inherit;
  font-size: 11px;
  white-space: nowrap;
}

.call-button--dismiss {
  color: var(--text);
  background: var(--surface-hover);
}

.call-button--dismiss:hover:not(:disabled) {
  color: var(--text);
  background: #e2e6e9;
}

.call-surface-enter-active,
.call-surface-leave-active,
.dtmf-enter-active,
.dtmf-leave-active {
  transition:
    opacity var(--motion-base) var(--ease-standard),
    transform var(--motion-base) var(--ease-standard);
}

.call-surface-enter-from,
.call-surface-leave-to {
  opacity: 0;
  transform: translateY(var(--space-2));
}

.dtmf-enter-from,
.dtmf-leave-to {
  opacity: 0;
  transform: translateY(calc(var(--space-2) * -1));
}

@media (max-width: 860px) {
  .call-surface__content {
    padding-top: max(38px, env(safe-area-inset-top));
  }

  .call-surface__identity :deep(.avatar--large) {
    width: 96px;
    height: 96px;
    font-size: 26px;
  }

  .call-surface__primary-actions {
    padding-bottom: max(20px, env(safe-area-inset-bottom));
  }
}

@media (max-height: 760px) {
  .call-surface__content {
    padding-top: max(20px, env(safe-area-inset-top));
  }

  .call-surface__identity :deep(.avatar--large) {
    width: 68px;
    height: 68px;
    margin-bottom: 4px;
    font-size: 19px;
  }

  .call-surface__status {
    min-height: 42px;
    margin-top: 6px;
  }

  .call-surface__controls {
    padding-top: 12px;
  }

  .call-surface__content.is-dtmf-open {
    padding-bottom: 18px;
  }

  .call-surface__content.is-dtmf-open .call-surface__identity > span,
  .call-surface__content.is-dtmf-open .call-surface__line {
    display: none;
  }

  .call-surface__dtmf {
    grid-template-rows: 34px repeat(4, 62px);
  }

  .call-surface__dtmf .keypad__key {
    width: 56px;
    height: 56px;
    align-self: center;
    justify-self: center;
  }

  .call-surface__primary-actions {
    --keypad-action-primary-size: 56px;
    --keypad-action-secondary-size: 48px;

    min-height: 96px;
    padding-block: 8px 10px;
  }
}

@media (prefers-reduced-motion: reduce) {
  .call-surface-enter-active,
  .call-surface-leave-active,
  .dtmf-enter-active,
  .dtmf-leave-active,
  .call-control__icon,
  .call-footer-action__icon {
    transition: none;
    animation: none;
  }
}

</style>
