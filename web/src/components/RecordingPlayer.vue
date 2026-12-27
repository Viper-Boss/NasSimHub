<script setup lang="ts">
import { audioWord } from '../i18n/audioReview'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { earlyEnd } from '../utils/recordingAudit'
import { waveform } from '../utils/recordingCenter'
import { recordingText } from '../i18n/recordingCenter'
import { Pause, Play } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import { claimRecordingPlayback, releaseRecordingPlayback } from '../utils/recordingPlayback'
import {
  applySelectedAudioOutput,
  audioState,
  cancelSelectedAudioOutputApplication
} from '../state/audio'

const props = withDefaults(
  defineProps<{
    cues?: {start:number;end:number;text:string}[]
    src: string
    expectedSeconds?: number
    label?: string
    compact?: boolean
  }>(),
  {
    label: '',
    compact: false
  }
)

const { t,locale } = useI18n()
const words=computed(()=>recordingText(locale.value))
const rate=ref(1)
const wave=ref<number[]>([])
const loading=ref(false)
const unavailable=ref(false)
let pending:AbortController|undefined
function resetWave(){
  pending?.abort()
  pending=undefined
  loading.value=false
  unavailable.value=false
  wave.value=[]
}
async function buildWave(){
  if(loading.value || !duration.value || props.compact)return
  if(duration.value>900){unavailable.value=true;return}
  const request=new AbortController()
  pending=request
  loading.value=true
  try{
    const data=await waveform(props.src, request.signal)
    if(!request.signal.aborted){wave.value=data;unavailable.value=!data.length}
  }catch{if(!request.signal.aborted)unavailable.value=true}
  finally{if(!request.signal.aborted)loading.value=false}
}
function changeRate(){
  const options=[0.75,1,1.25,1.5,2]
  rate.value=options[(options.indexOf(rate.value)+1)%options.length] ?? 1
  if(audio.value)audio.value.playbackRate=rate.value
}
const audio = ref<HTMLAudioElement>()
const currentTime = ref(0)
const duration = ref(0)
const playing = ref(false)
const playbackError = ref('')
let disposed = false

const accessibleLabel = computed(() => props.label || t('recordings.playback'))
const volume = computed(() =>
  Math.min(1, Math.max(0, audioState.recordingPlaybackVolume / 100))
)
const timelineMaximum = computed(() => Math.max(1, duration.value))
const timelineValue = computed(() =>
  Math.min(timelineMaximum.value, Math.max(0, currentTime.value))
)

function playbackTime(seconds: number): string {
  const normalized = Number.isFinite(seconds) ? Math.max(0, Math.floor(seconds)) : 0
  const hours = Math.floor(normalized / 3600)
  const minutes = Math.floor((normalized % 3600) / 60)
  const remainder = normalized % 60
  if (hours > 0) {
    return `${hours}:${String(minutes).padStart(2, '0')}:${String(remainder).padStart(2, '0')}`
  }
  return `${minutes}:${String(remainder).padStart(2, '0')}`
}

function syncTimeline(element: HTMLAudioElement): void {
  currentTime.value = Number.isFinite(element.currentTime) ? element.currentTime : 0
  duration.value = Number.isFinite(element.duration) ? element.duration : 0
}

function onMetadata(event: Event): void {
  const element=event.currentTarget as HTMLAudioElement
  if(element.playbackRate!==rate.value)element.playbackRate=rate.value
  playbackError.value = ''
  syncTimeline(event.currentTarget as HTMLAudioElement)
}

function onTimeUpdate(event: Event): void {
  syncTimeline(event.currentTarget as HTMLAudioElement)
}

function onPlay(): void {
  playing.value = true
  playbackError.value = ''
}

function onPause(event: Event): void {
  playing.value = false
  syncTimeline(event.currentTarget as HTMLAudioElement)
}

function onEnded(event: Event): void {
  playing.value = false
  syncTimeline(event.currentTarget as HTMLAudioElement)
  const expected = Math.max(duration.value, props.expectedSeconds ?? 0)
  if (earlyEnd(currentTime.value, expected)) {
    playbackError.value = (audioWord(locale.value,'short')) +
      ' · ' + playbackTime(currentTime.value) + ' / ' + playbackTime(expected)
  }
}

function onError(): void {
  playing.value = false
  playbackError.value = t('audio.playbackFailed')
}

function resetPlayback(): void {
  playing.value = false
  currentTime.value = 0
  duration.value = 0
  playbackError.value = ''
}

const transcriptBox=ref<HTMLElement>()
const currentCue=computed(()=>props.cues?.findIndex(c=>currentTime.value>=c.start&&currentTime.value<c.end)??-1)
watch(currentCue,i=>{
  const box=transcriptBox.value,item=box?.children[i] as HTMLElement|undefined
  if(!box||!item||box.contains(document.activeElement))return
  if(item.offsetTop<box.scrollTop||item.offsetTop+item.offsetHeight>box.scrollTop+box.clientHeight){
    box.scrollTop=Math.max(0,item.offsetTop-box.clientHeight/3)
  }
},{flush:'post'})
function seekCue(second:number){
  const el=audio.value
  if(!el||!duration.value||!Number.isFinite(second)||second<0||second>duration.value)return
  el.currentTime=second
  currentTime.value=second
  if(el.paused)void togglePlayback()
}
function seek(event: Event): void {
  const element = audio.value
  if (!element || duration.value <= 0) return
  const nextTime = (event.currentTarget as HTMLInputElement).valueAsNumber
  if (!Number.isFinite(nextTime)) return
  element.currentTime = Math.min(duration.value, Math.max(0, nextTime))
  currentTime.value = element.currentTime
}

async function togglePlayback(): Promise<void> {
  const element = audio.value
  if (!element) return
  if (!element.paused) {
    element.pause()
    return
  }

  playbackError.value = ''
  element.volume = volume.value
  if (!(await applySelectedAudioOutput(element))) {
    playbackError.value =
      audioState.outputRoutingError || t('audio.playbackFailed')
    return
  }
  try {
    if (disposed || audio.value !== element) return
    claimRecordingPlayback(element)
    await element.play()
  } catch (error) {
    playbackError.value =
      error instanceof Error ? error.message : t('audio.playbackFailed')
  }
}

watch(volume, nextVolume => {
  if (audio.value) audio.value.volume = nextVolume
})

watch(
  () => audioState.selectedOutputID,
  () => {
    const element = audio.value
    if (element && !element.paused) void applySelectedAudioOutput(element)
  }
)

watch(() => props.src, () => {resetWave();resetPlayback()})

onBeforeUnmount(() => {
  disposed = true
  resetWave()
  const element = audio.value
  if (!element) return
  element.pause()
  releaseRecordingPlayback(element)
  cancelSelectedAudioOutputApplication(element)
})
</script>

<template>
  <div
    class="recording-audio-player"
    :class="{ 'recording-audio-player--compact': compact }"
    role="group"
    :aria-label="accessibleLabel"
  >
    <audio
      ref="audio"
      class="recording-audio-player__native"
      :src="src"
      :volume="volume"
      preload="metadata"
      @durationchange="onMetadata"
      @loadedmetadata="onMetadata"
      @timeupdate="onTimeUpdate"
      @play="onPlay"
      @pause="onPause"
      @ended="onEnded"
      @emptied="resetPlayback"
      @error="onError"
    />

    <button
      class="recording-audio-player__toggle"
      type="button"
      :aria-label="playing ? t('recordings.pause') : t('recordings.play')"
      :title="playing ? t('recordings.pause') : t('recordings.play')"
      @click="togglePlayback"
    >
      <Pause v-if="playing" :size="compact ? 15 : 17" fill="currentColor" />
      <Play v-else :size="compact ? 15 : 17" fill="currentColor" />
    </button>

    <span class="recording-audio-player__progress">
      <span v-if="!compact" class="recording-tools">
        <button type="button" :aria-label="words.speed+' '+rate+'×'" @click="changeRate">{{ rate }}×</button>
        <button v-if="!wave.length && !unavailable" type="button" :disabled="loading || !duration" @click="buildWave">{{ loading ? '…' : words.waveform }}</button>
        <small v-if="unavailable">{{words.simple}}</small>
      </span>
      <span class="recording-audio-player__timeline" :class="{'with-wave':wave.length}">
        <span v-if="wave.length" class="peak-bars" aria-hidden="true">
          <i v-for="(height,index) in wave" :key="index" :class="{played:index / wave.length < timelineValue / timelineMaximum}" :style="{height:height+'%'}" />
        </span>
        <progress
          :value="timelineValue"
          :max="timelineMaximum"
          aria-hidden="true"
        />
        <input
          class="ui-range"
          type="range"
          min="0"
          :max="timelineMaximum"
          step="0.1"
          :value="timelineValue"
          :disabled="duration <= 0"
          :aria-label="t('recordings.seek')"
          :aria-valuetext="playbackTime(currentTime)"
          @input="seek"
        />
      </span>
      <span class="recording-audio-player__time" aria-hidden="true">
        <span>{{ playbackTime(currentTime) }}</span>
        <span>{{ playbackTime(duration) }}</span>
      </span>
    </span>

    <div v-if="!compact&&cues?.length" ref="transcriptBox" class="cue-list" :aria-label="words.cues">
      <button v-for="(cue,i) in cues" :key="i" type="button" :disabled="!duration||cue.start>duration"
        :aria-current="i===currentCue?'true':undefined" @click="seekCue(cue.start)">
        <b>{{playbackTime(cue.start)}}</b><span>{{cue.text}}</span>
      </button>
    </div>
    <span
      v-if="playbackError"
      class="recording-audio-player__error"
      role="alert"
    >
      {{ playbackError }}
    </span>
  </div>
</template>

<style scoped>
.recording-tools {display:flex;gap:6px;flex-wrap:wrap;align-items:center}
.recording-tools button {background:var(--surface);color:var(--accent-strong);border:1px solid var(--accent-border);padding:4px 9px;border-radius:12px;font-size:12px}
.recording-tools small {color:var(--muted);font-size:11px}
.recording-audio-player__timeline.with-wave {height:50px}
.with-wave progress {display:none}
.recording-audio-player__timeline.with-wave input {height:100%;cursor:pointer}
.peak-bars {display:flex;gap:1px;align-items:center;height:100%;pointer-events:none}
.peak-bars i {flex:1;background:var(--muted);min-height:1px;border-radius:4px;opacity:.6}
.peak-bars .played {background:var(--accent-strong);opacity:1}

.cue-list{grid-column:1/-1;position:relative;max-height:13rem;overflow:auto;overscroll-behavior:contain}
.cue-list button{display:flex;gap:10px;align-items:baseline;width:100%;text-align:start;padding:8px 10px;border-radius:8px;font-size:13px;line-height:1.6;overflow-wrap:anywhere}
.cue-list button b{color:var(--accent);font-variant-numeric:tabular-nums}
.cue-list button[aria-current=true],.cue-list button:hover{background:var(--accent-soft)}
.recording-audio-player {
  display: grid;
  width: 100%;
  min-width: 0;
  grid-template-columns: 40px minmax(0, 1fr);
  align-items: center;
  gap: 12px;
}

.recording-audio-player__native {
  display: none;
}

.recording-audio-player__toggle {
  display: inline-grid;
  width: 40px;
  height: 40px;
  place-items: center;
  color: var(--on-accent);
  background: var(--accent);
  border-radius: 50%;
  transition:
    background-color var(--motion-base) var(--ease-standard),
    transform var(--motion-fast) var(--ease-standard);
}

.recording-audio-player__toggle:hover {
  background: var(--accent-strong);
}

.recording-audio-player__toggle:active {
  transform: scale(0.96);
}

.recording-audio-player__toggle:focus-visible,
.recording-audio-player__progress {
  display: grid;
  min-width: 0;
  gap: 2px;
}

.recording-audio-player__timeline {
  position: relative;
  display: block;
  height: 18px;
}

.recording-audio-player__timeline progress,
.recording-audio-player__timeline input {
  position: absolute;
  top: 50%;
  left: 0;
  width: 100%;
  margin: 0;
  transform: translateY(-50%);
}

.recording-audio-player__timeline progress {
  height: 4px;
  overflow: hidden;
  appearance: none;
  background: var(--control-muted);
  border: 0;
  border-radius: var(--radius-pill);
}

.recording-audio-player__timeline progress::-webkit-progress-bar {
  background: var(--control-muted);
  border-radius: var(--radius-pill);
}

.recording-audio-player__timeline progress::-webkit-progress-value {
  background: var(--accent-strong);
  border-radius: var(--radius-pill);
}

.recording-audio-player__timeline progress::-moz-progress-bar {
  background: var(--accent-strong);
  border-radius: var(--radius-pill);
}

.recording-audio-player__timeline input {
  --ui-range-track-color: transparent;
  --ui-range-progress-color: transparent;
  --ui-range-thumb-size: 12px;

  height: 18px;
}

.recording-audio-player__time {
  display: flex;
  min-width: 0;
  justify-content: space-between;
  color: var(--muted);
  font-size: 12px;
  font-variant-numeric: tabular-nums;
  line-height: 1.2;
}

.recording-audio-player__error {
  grid-column: 1 / -1;
  color: var(--danger);
  font-size: 12px;
}

.recording-audio-player--compact {
  grid-template-columns: 32px minmax(0, 1fr);
  gap: 8px;
}

.recording-audio-player--compact .recording-audio-player__toggle {
  width: 32px;
  height: 32px;
}

@media (prefers-reduced-motion: reduce) {
  .recording-audio-player__toggle {
    transition: none;
  }
}
</style>
