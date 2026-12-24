<script setup lang="ts">
import { computed } from 'vue'

const props = withDefaults(defineProps<{ progress?: number; active?: boolean; ready?: boolean; size?: number }>(),
  { progress: 0, active: false, ready: false, size: 20 })
const length = 2 * Math.PI * 9
// Always leave a visible arc, so that the turning ring shows work before the first byte.
const arc = computed(() => props.ready ? length : Math.max(0.08, Math.min(1, props.progress)) * length)
</script>

<template>
  <svg class="update-ring" :class="{ active, ready }" :width="size" :height="size" viewBox="0 0 24 24" aria-hidden="true">
    <circle class="track" cx="12" cy="12" r="9" />
    <circle v-if="active || ready" class="arc" cx="12" cy="12" r="9" :stroke-dasharray="`${arc} ${length}`" />
    <path v-if="!active" d="M12 7.5v8m-3.2-3.2 3.2 3.2 3.2-3.2" />
  </svg>
</template>

<style scoped>
.update-ring { flex: none; fill: none; stroke-width: 2.4; stroke-linecap: round; stroke-linejoin: round; }
.update-ring .track { stroke: currentColor; opacity: .22; }
.update-ring .arc { stroke: var(--accent); transform: rotate(-90deg); transform-origin: 50% 50%; transition: stroke-dasharray .6s ease; }
.update-ring path { stroke: currentColor; stroke-width: 2; }
.update-ring.active { animation: update-turn 1.6s linear infinite; }
@keyframes update-turn { to { transform: rotate(360deg); } }
@media (prefers-reduced-motion: reduce) { .update-ring.active { animation: none; } .update-ring .arc { transition: none; } }
</style>
