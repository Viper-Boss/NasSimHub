<script setup lang="ts">
import { audioWord } from '../i18n/audioReview'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Report } from '../state/quality'
import { peaksAt, replay } from '../utils/callReplay'

const props = defineProps<{ report: Report }>()
const { locale } = useI18n()

const timeline = computed(() => replay(props.report))
const position = ref(0)
const peaks = computed(() => peaksAt(props.report.history, position.value - timeline.value.offset))
function time(ms: number) {
  return Math.floor(ms / 60000) + ':' + ((ms % 60000) / 1000).toFixed(3).padStart(6,'0')
}
</script>

<template>
  <details class="replay">
    <summary class="ui-disclosure-summary">{{ audioWord(locale,'replay') }}</summary>
    <small>{{ timeline.setup === null
      ? audioWord(locale,'byMonitor')
      : audioWord(locale,'byAnswer') }}</small>
    <small>{{ audioWord(locale,'hint') }}</small>
    <div v-if="report.history && timeline.end" class="scrub">
      <output>{{ time(position) }}</output>
      <span v-for="(value,i) in peaks" :key="i">{{ i ? '↓' : '↑' }} {{ value == null ? '—' : value + '%' }}</span>
      <input class="ui-range" v-model.number="position" type="range" min="0" :max="timeline.end" step="1"
        :aria-label="audioWord(locale,'position')" :aria-valuetext="time(position)">
    </div>
    <ol>
      <li v-for="event in timeline.known" :key="event.kind">
        <button type="button" :disabled="!report.history" :class="{here:position === event.at}"
          @click="position = event.at!">
          <time>{{ time(event.at!) }}</time><span>{{ audioWord(locale,event.kind) }}</span>
        </button>
      </li>
    </ol>
    <small v-if="timeline.unknown.length">{{ audioWord(locale,'unknown') }} ·
      {{ timeline.unknown.map(e=>audioWord(locale,e.kind)).join(locale.startsWith('zh') ? '、' : ', ') }}</small>
  </details>
</template>

<style scoped>
.replay { margin-top:12px; border:1px solid var(--border); border-radius:14px; padding:12px; overflow-wrap:anywhere }
summary { cursor:pointer; font-weight:650; color:var(--text) }
small { display:block; margin-top:8px; color:var(--muted) }
.scrub { display:flex; gap:14px; flex-wrap:wrap; margin-top:12px; font-variant-numeric:tabular-nums }
.scrub output { margin-right:auto; color:var(--text) }
.scrub input { width:100%; min-width:0; accent-color:var(--accent); cursor:pointer }
ol { margin:8px 0; padding:0; list-style:none }
li button { display:flex; align-items:baseline; flex-wrap:wrap; gap:4px 12px; border:none; border-radius:8px; padding:8px; width:100%; text-align:start; background:transparent; cursor:pointer; color:var(--text) }
li button:disabled { cursor:default }
li button.here, li button:hover { background:var(--accent-soft) }
time { font-variant-numeric:tabular-nums; color:var(--accent-strong) }
</style>
