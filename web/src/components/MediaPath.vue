<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { mediaWords } from '../i18n/mediaPath'
import type { PathTiming } from '../utils/mediaPath'
const { locale } = useI18n()
const words = computed(() => mediaWords(locale.value))
const props = defineProps<{ data: PathTiming; live?: boolean }>()
const pcm = computed(() => props.data.pcm)
const active = computed(() => props.live && (pcm.value?.capture.current_ms || pcm.value?.playback.current_ms))
const duration = (ms:number) => ms < 1000 ? ms + ' ms' : (ms / 1000).toFixed(1) + ' s'
</script>
<template>
  <details class="media-path">
    <summary class="ui-disclosure-summary">{{ words.paths }} · {{ active ? words.live : words.gap }}</summary>
    <dl>
      <dt>{{ words.local }}</dt><dd>{{ duration(data.local) }}</dd>
      <dt>{{ words.rtc }}</dt><dd>{{ duration(data.transport) }}</dd>
      <template v-for="k in (['capture','playback'] as const)" :key="k">
        <dt>{{ k==='capture' ? words.incoming : words.outgoing }}</dt>
        <dd v-if="pcm?.[k].frames">{{ duration(pcm[k].gap_ms) }} · {{ pcm[k].gaps }} {{ words.times }}</dd>
        <dd v-else>—</dd>
      </template>
      <dt>{{ words.drops }}</dt>
      <dd>{{ pcm ? pcm.dropped + ' ' + words.frames : '—' }}</dd>
    </dl>
    <p>{{ words.note }}</p>
  </details>
</template>
<style scoped>
.media-path{margin:8px 0;color:var(--muted-strong);line-height:1.55;overflow-wrap:anywhere}
summary{cursor:pointer;font-weight:600;color:var(--accent-strong);padding:4px 0}
dl{display:grid;grid-template-columns:minmax(0,1fr) auto;gap:5px 10px;margin:6px 0}
dd{margin:0;color:var(--text);font-variant-numeric:tabular-nums;text-align:end}
p{font-size:.93em;margin:6px 0}
</style>
