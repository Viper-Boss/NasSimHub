<script setup lang="ts">
import { screeningWord } from '../i18n/callScreening'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { CallSession } from '../api/types'
import { handoffWord as word } from '../i18n/handoffMessages'
import { callState, requestActiveCallRefresh } from '../state/call'
import { canRequestHandoff, cancelHandoff, createHandoff, handoff, receiveHandoff } from '../state/callHandoff'
import { callMediaState, resumeCallAudio } from '../state/callMedia'

const props = defineProps<{ session: CallSession; now: number }>()
const { locale } = useI18n()
const takeover = computed(() => screeningWord(locale.value, 'takeover'))
const handoffSeconds = computed(() => Math.max(0, Math.ceil((handoff.expiresAt - props.now) / 1000)))

// Component is keyed by call ID. Never retarget an old control after a line changes.
const renderedID = props.session.id
function requestTransfer() {
  if (!callState.busy) void createHandoff(callState.session, renderedID, requestActiveCallRefresh)
}
function receiveTransfer() {
  if (!callState.busy) receiveHandoff(callState.session, renderedID)
}
</script>

<template>
  <div class="handoff" aria-live="polite">
    <template v-if="handoff.stage === 'waiting'">
      <span>{{ word(locale, 'dial') }}</span>
      <strong dir="ltr">**{{ handoff.code }}#</strong>
    </template>
    <span v-else-if="handoff.stage === 'invited'">
      {{ word(locale, 'invited') }}
    </span>
    <span v-else-if="handoff.stage === 'connecting' || handoff.stage === 'accepted'">
      {{ word(locale, 'connecting') }}
    </span>
    <span v-else-if="handoff.stage === 'creating'">{{ word(locale, 'creating') }}</span>
    <span v-else-if="handoff.stage === 'expired'">{{ word(locale, 'expired') }}</span>
    <span v-else-if="handoff.stage === 'failed'" role="alert">
      {{ word(locale, 'failed') }}
    </span>
    <small v-if="handoff.stage === 'waiting' || handoff.stage === 'invited'">
      {{ word(locale, 'expires').replace('{s}', String(handoffSeconds)) }}
    </small>
    <div>
      <button v-if="['idle','expired','failed'].includes(handoff.stage)" type="button"
        :disabled="callState.busy || !canRequestHandoff(session)" @click="requestTransfer">
        {{ session.assistant_takeover ? takeover : word(locale, 'create') }}
      </button>
      <template v-else-if="handoff.stage !== 'accepted'">
        <button v-if="handoff.stage === 'connecting' && callMediaState.playbackBlocked" type="button" @click="resumeCallAudio">
          {{ word(locale, 'audio') }}
        </button>
        <button v-if="handoff.stage === 'invited'" type="button" :data-call-id="session.id"
          :disabled="callState.busy || !handoffSeconds" @click="receiveTransfer">
          {{ word(locale, 'accept') }}
        </button>
        <button type="button" class="cancel" @click="cancelHandoff(session.id)">
          {{ word(locale, 'cancel') }}
        </button>
      </template>
    </div>
  </div>
</template>

<style scoped>
.handoff { display: grid; justify-items: center; gap: 7px; font-size: 14px; text-align: center; }
.handoff strong { font: 600 23px/1.3 ui-monospace, monospace; letter-spacing: .08em; }
.handoff small { color: var(--muted); font-variant-numeric: tabular-nums; }
.handoff > div { display: flex; flex-wrap: wrap; justify-content: center; gap: 8px; }
.handoff button { min-height: 40px; padding: 8px 12px; border: 1px solid var(--border); border-radius: 12px; background: var(--accent-soft); color: var(--accent-strong); cursor: pointer; }
.handoff .cancel { background: transparent; color: inherit; }
.handoff button:disabled { opacity: .55; cursor: default; }
</style>
