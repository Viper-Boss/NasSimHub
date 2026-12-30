<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { signalGrade } from '../i18n/fleetVitals'

const props = defineProps<{ bars: number | null; reading: string | null }>()
const { locale, t } = useI18n()
const label = computed(() => {
  if (props.bars == null) return t('signal.unknown')
  return signalGrade(props.bars, locale.value)
})
const hint = computed(() => props.reading?.endsWith('dBm') ? 'RSRP ' + props.reading : props.reading)
</script>

<template>
  <span class="home-signal" :title="hint || undefined" role="img" :aria-label="[label, hint].filter(Boolean).join(' · ')">
    <svg width="18" height="15" viewBox="0 0 18 15" aria-hidden="true">
      <rect v-for="i in 4" :key="i" :x="(i-1)*5" :y="13-i*3" width="3" :height="2+i*3" rx="1"
            fill="currentColor" :opacity="bars != null && i <= bars ? 1 : 0.28" />
    </svg>
    {{ label }}
  </span>
</template>

<style scoped>
.home-signal {display:inline-flex;align-items:center;gap:6px;white-space:nowrap}
.home-signal svg {flex:none}
</style>
