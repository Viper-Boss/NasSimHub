<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, watch, useId } from 'vue'
import { mediaWords } from '../i18n/mediaPath'
import { useSpeakerTest } from '../state/speakerTest'
import { callMediaState, reconnectCallInput } from '../state/callMedia'
import { AlertCircle, LoaderCircle, Mic, Square, Volume2 } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import {
  audioState,
  inputDeviceMissing,
  outputDeviceMissing,
  refreshAudioDevices,
  setSelectedAudioInput,
  setSelectedAudioOutput,
  startMicrophoneTest,
  stopMicrophoneTest
} from '../state/audio'
import SelectControl from './SelectControl.vue'

const props = withDefaults(
  defineProps<{
    compact?: boolean
    refreshOnMount?: boolean
  }>(),
  {
    compact: false,
    refreshOnMount: true
  }
)

const { t,locale } = useI18n()
const words=computed(()=>mediaWords(locale.value))
const {status:speakerTest,stop:stopSpeaker,toggle:toggleSpeaker}=useSpeakerTest()
const testLabel=useId()
const missingInput = computed(() => inputDeviceMissing())
const missingOutput = computed(() => outputDeviceMissing())
const microphoneTestRunning = computed(
  () =>
    audioState.microphoneTestStatus === 'requesting' ||
    audioState.microphoneTestStatus === 'active'
)
const inputOptions = computed(() => [
  { value: '', label: t('common.systemDefault') },
  ...(missingInput.value && audioState.selectedInputID
    ? [{
        value: audioState.selectedInputID,
        label: t('audio.selectedMicrophoneUnavailable')
      }]
    : []),
  ...audioState.inputs.map((device, index) => ({
    value: device.deviceId,
    label: deviceLabel(device, 'microphone', index)
  }))
])
const outputOptions = computed(() => [
  { value: '', label: t('common.systemDefault') },
  ...(missingOutput.value && audioState.selectedOutputID
    ? [{
        value: audioState.selectedOutputID,
        label: t('audio.selectedSpeakerUnavailable')
      }]
    : []),
  ...audioState.outputs.map((device, index) => ({
    value: device.deviceId,
    label: deviceLabel(device, 'speaker', index)
  }))
])

function deviceLabel(
  device: MediaDeviceInfo,
  kind: 'microphone' | 'speaker',
  index: number
): string {
  const kindLabel = t(`audio.${kind}`)
  return device.label || t('audio.deviceNumber', { kind: kindLabel, number: index + 1 })
}

function selectInput(deviceID: string): void {
  setSelectedAudioInput(deviceID)
}

function selectOutput(deviceID: string): void {
  setSelectedAudioOutput(deviceID)
}

function useDefaultOutput(): void {
  setSelectedAudioOutput('')
}

function toggleMicrophoneTest(): void {
  stopSpeaker()
  if (microphoneTestRunning.value) stopMicrophoneTest()
  else void startMicrophoneTest()
}

watch(()=>[audioState.selectedOutputID,audioState.callVolume,missingOutput.value,callMediaState.callID],
  ()=>stopSpeaker(),{flush:'sync'})

onMounted(() => {
  if (props.refreshOnMount) void refreshAudioDevices()
})

onBeforeUnmount(() => {
  stopSpeaker()
  stopMicrophoneTest()
})
</script>

<template>
  <div class="audio-device-controls" :class="{ 'is-compact': compact }">
    <div class="audio-device-controls__fields">
      <div class="field">
        <span><Mic :size="14" />{{ t('audio.microphone') }}</span>
        <SelectControl
          :model-value="audioState.selectedInputID"
          :options="inputOptions"
          :label="t('audio.microphone')"
          :disabled="audioState.inputRoutingStatus === 'switching'"
          @change="selectInput"
        />
        <small v-if="missingInput" class="field-error">
          {{ t('audio.microphoneUnavailable') }}
        </small>
        <small v-else-if="audioState.inputRoutingStatus === 'switching'">
          {{ t('audio.switchingMicrophone') }}
        </small>
        <small v-else-if="audioState.inputRoutingError" class="field-error">
          {{ audioState.inputRoutingError }}
        </small>
      </div>

      <div class="field">
        <span><Volume2 :size="14" />{{ t('audio.speaker') }}</span>
        <SelectControl
          :model-value="audioState.selectedOutputID"
          :options="outputOptions"
          :label="t('audio.speaker')"
          :disabled="!audioState.outputSelectionSupported"
          @change="selectOutput"
        />
        <template v-if="!audioState.outputSelectionSupported">
          <small class="field-error">{{ t('audio.defaultOutputOnly') }}</small>
          <button
            v-if="audioState.selectedOutputID"
            class="text-button audio-device-controls__default"
            type="button"
            @click="useDefaultOutput"
          >
            {{ t('audio.useSystemDefault') }}
          </button>
        </template>
        <small v-else-if="audioState.outputRoutingError" class="field-error">
          {{ audioState.outputRoutingError }}
        </small>
      </div>
    </div>

    <section class="microphone-test" :aria-labelledby="testLabel">
      <div>
        <strong :id="testLabel">{{ t('audio.microphoneTest') }}</strong>
        <small v-if="audioState.microphoneTestStatus === 'active'">
          {{ t('common.durationSeconds', { count: audioState.microphoneTestSeconds }) }}
        </small>
      </div>
      <div
        class="microphone-level"
        role="meter"
        :aria-label="t('audio.microphoneLevel')"
        aria-valuemin="0"
        aria-valuemax="100"
        :aria-valuenow="Math.round(audioState.microphoneTestLevel * 100)"
      >
        <span :style="{ width: `${audioState.microphoneTestLevel * 100}%` }" />
      </div>
      <button
        class="secondary-button microphone-test__button"
        type="button"
        @click="toggleMicrophoneTest"
      >
        <LoaderCircle
          v-if="audioState.microphoneTestStatus === 'requesting'"
          class="spin"
          :size="15"
        />
        <Square v-else-if="audioState.microphoneTestStatus === 'active'" :size="14" />
        <Mic v-else :size="15" />
        {{ microphoneTestRunning ? t('audio.stopTest') : t('audio.testMicrophone') }}
      </button>
      <p v-if="audioState.microphoneTestError" class="field-error">
        {{ audioState.microphoneTestError }}
      </p>
      <p v-else-if="audioState.microphoneAccessStatus==='denied'" class="field-error">{{ words.denied }}</p>
      <button v-if="callMediaState.status==='active' && !callMediaState.inputRunning && !callMediaState.muted"
        type="button" class="text-button" :disabled="missingInput || audioState.inputRoutingStatus==='switching'"
        @click="reconnectCallInput">{{words.reconnect}}</button>
    </section>

    <section class="microphone-test">
      <button type="button" class="secondary-button microphone-test__button"
        :disabled="missingOutput || microphoneTestRunning" @click="toggleSpeaker">
        <Square v-if="speakerTest==='playing'" :size="14" />
        <Volume2 v-else :size="15" />
        {{speakerTest==='playing'?words.playing:words.speaker}}
      </button>
      <small role="status">{{speakerTest==='idle'||speakerTest==='playing'?words.localOnly:words[speakerTest]}}</small>
    </section>

    <p v-if="audioState.devicesStatus === 'error'" class="audio-device-controls__error" role="alert">
      <AlertCircle :size="15" />
      {{ audioState.devicesError }}
    </p>
  </div>
</template>

<style scoped>
.audio-device-controls {
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.audio-device-controls__fields {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px;
}

.audio-device-controls.is-compact {
  gap: 16px;
}

.audio-device-controls.is-compact .audio-device-controls__fields {
  grid-template-columns: minmax(0, 1fr);
}

.field > span {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.field select {
  min-height: 40px;
  font-size: 13px;
}

.field small {
  font-size: 10px;
}

.audio-device-controls__default {
  align-self: flex-start;
}

.microphone-test {
  display: flex;
  flex-direction: column;
  gap: 9px;
  padding-top: 14px;
  border-top: 1px solid var(--border);
}

.microphone-test > div:first-child {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.microphone-test strong {
  font-size: 12px;
}

.microphone-test small {
  color: var(--muted);
  font-variant-numeric: tabular-nums;
  font-size: 10px;
}

.microphone-level {
  height: 8px;
  overflow: hidden;
  background: var(--surface-hover);
  border-radius: var(--radius-xs);
}

.microphone-level > span {
  display: block;
  width: 0;
  height: 100%;
  background: var(--accent);
  border-radius: inherit;
  transition: width var(--motion-fast) linear;
}

.microphone-test__button {
  display: inline-flex;
  min-height: 36px;
  align-items: center;
  align-self: flex-start;
  gap: 6px;
  padding: 0 11px;
}

.microphone-test .field-error {
  margin: 0;
}

.audio-device-controls__error {
  display: flex;
  align-items: flex-start;
  gap: 7px;
  margin: 0;
  color: var(--danger);
  font-size: 10px;
  line-height: 1.45;
}

@media (max-width: 860px) {
  .audio-device-controls__fields {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
