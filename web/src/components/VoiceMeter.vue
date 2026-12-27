<script setup lang="ts">
import { translations } from '../i18n/voiceMeter'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { diagnostic, type DuplexReadings } from '../utils/voiceLevels'
const props = defineProps<{
  sound: DuplexReadings
  downLoss: number | null
  downJitter: number | null
  history?: boolean
}>()
const { locale } = useI18n()
const zh = computed(() => locale.value.startsWith('zh'))
const tr = (en: keyof typeof translations) => (zh.value ? translations[en] : en)
const fmt = (v: number | null, suffix: string) =>
  typeof v === 'number' && Number.isFinite(v) ? Math.round(v * 10) / 10 + suffix : '—'
const readings = computed(() =>
  [props.sound.up, props.sound.down].map((s, i) => {
    const status = diagnostic(s, props.history)
    const jitter = i ? props.downJitter : props.sound.upJitter,
      loss = i ? props.downLoss : props.sound.upLoss
    const hint =
      (jitter ?? 0) > 40 || (loss ?? 0) > 3
        ? tr('Unstable network')
        : status === 'missing'
          ? tr('No sample')
          : status === 'clipped'
            ? i
              ? tr('Possible clipping at the remote input')
              : tr('Possible clipping. Lower mic gain')
            : status === 'quiet'
              ? i
                ? tr('Quiet. Check the remote microphone')
                : tr('Quiet. Check the microphone')
              : tr('Measured')
    return { name: i ? tr('Downlink') : tr('Uplink'), s, jitter, loss, hint }
  })
)
</script>
<template>
  <div class="duplex">
    <div v-for="row in readings" :key="row.name">
      <strong>{{ row.name }} · {{ fmt(history ? row.s.peak : row.s.db, ' dBFS') }}</strong>
      <small
        >{{ tr('Longest quiet') }} {{ fmt(row.s.frames ? row.s.longest : null, ' s') }} ·
        {{ tr('Possible clipping windows') }} {{ row.s.clips }} / {{ row.s.frames }}</small
      >
      <small
        >{{ tr('Loss') }} {{ fmt(row.loss, '%') }} · {{ tr('Jitter') }}
        {{ fmt(row.jitter, ' ms') }}</small
      >
      <b>{{ row.hint }}</b>
    </div>
  </div>
  <small>{{
    history
      ? tr('Review shows peak levels, cumulative receive loss and maximum reported send loss.')
      : tr('Samples cover browser and gateway audio. Muted and missing samples are excluded.')
  }}</small>
</template>
<style scoped>
.duplex {
  display: grid;
  gap: 8px;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 180px), 1fr));
}
.duplex div {
  display: grid;
  gap: 5px;
  padding: 10px;
  border-radius: 12px;
  background: var(--surface);
  border: 1px solid var(--border);
  font-size: 12px;
}
.duplex b {
  color: var(--accent);
}
small {
  color: var(--muted);
  line-height: 1.6;
}
</style>
