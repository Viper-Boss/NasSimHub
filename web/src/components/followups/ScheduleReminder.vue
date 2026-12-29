<script setup lang="ts">
import { computed, ref } from 'vue'
import { AlarmClock, Check, Clock3, Coffee, Sunrise, X } from '@lucide/vue'
import OverlayDialog from '../OverlayDialog.vue'
import { parseLocalSchedule } from '../workspace/communicationTime'
import { localInput, nextMorning, validReminder } from './model'
import { useWords } from './copy'

const props = defineProps<{ count: number; now: () => number; saving: boolean }>()
const emit = defineEmits<{ close: []; save: [time: number] }>()
const w = useWords()
const base = props.now()
const presets = [
  { id: 'min15', icon: Coffee, at: (ms: number) => ms + 900_000 },
  { id: 'hour', icon: Clock3, at: (ms: number) => ms + 3600_000 },
  { id: 'tomorrow', icon: Sunrise, at: nextMorning }
] as const
const custom = ref(localInput(base + 60 * 60_000))
const invalid = ref(false)
const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone
const end = computed(() => localInput(base + 31 * 86400_000))
function confirm(due: number) {
  invalid.value = !validReminder(due, props.now())
  if (!invalid.value && !props.saving) emit('save', due)
}
function submit() {
  confirm(Date.parse(parseLocalSchedule(custom.value)))
}
</script>

<template>
  <OverlayDialog :open="true" :label="w.schedule" size="small" @close="!saving && emit('close')">
    <form class="schedule" novalidate @submit.prevent="submit">
      <header><AlarmClock :size="20"/><strong>{{ w.schedule }}</strong><span>{{ count }} {{ w.total(count) }}</span>
        <button type="button" :aria-label="w.close" :disabled="saving" @click="emit('close')"><X :size="17" /></button>
      </header>
      <slot />
      <div class="presets">
        <button v-for="preset in presets" :key="preset.id" :disabled="saving" type="button" @click="confirm(preset.at(now()))">
          <component :is="preset.icon" :size="20" />{{ w[preset.id] }}
        </button>
      </div>
      <label>{{ w.custom }} <span>· {{ timezone }}</span>
        <input v-model="custom" type="datetime-local" :min="localInput(base)" :max="end" :aria-invalid="invalid" :disabled="saving" @input="invalid = false" />
      </label>
      <p v-if="invalid" role="alert">{{ w.invalid }}</p>
      <p>{{ w.help }}</p>
      <footer>
        <button type="button" class="secondary-button" :disabled="saving" @click="emit('close')">{{ w.cancel }}</button>
        <button class="primary-button" type="submit" :disabled="saving"><Check :size="17" />{{ saving ? w.waiting : w.confirm }}</button>
      </footer>
    </form>
  </OverlayDialog>
</template>

<style scoped>
.schedule {padding:22px;color:var(--text);display:grid;gap:17px;min-width:0;grid-template-columns:minmax(0,1fr);max-height:inherit;overflow:auto}
header,footer {display:flex;gap:10px;align-items:center}
header>svg,.presets svg {color:var(--accent)}
header button {margin-left:auto;background:none;border:0;padding:7px;border-radius:9px;color:var(--muted)}
button {display:flex;align-items:center;justify-content:center;cursor:pointer}
button:disabled {opacity:.55;cursor:default}
header strong {font-size:17px}
.presets {display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:8px}
.presets button {flex-direction:column;gap:9px;min-height:78px;padding:8px 4px;border-radius:12px;font-size:13px;line-height:1.4;background:var(--surface-subtle);border:1px solid var(--border);color:var(--text)}
.presets button:hover,header button:hover {background:var(--accent-soft);border-color:var(--accent-border)}
label {font-size:14px;font-weight:600}
input {display:block;box-sizing:border-box;margin-top:7px;width:100%;min-width:0;max-width:100%;padding:10px 12px;border:1px solid var(--border-strong);border-radius:10px;background:var(--background);color:var(--text);font-size:15px}
p,span {color:var(--muted);font-size:13px;font-weight:400;line-height:1.65;margin:0}
[role=alert] {color:var(--danger)}
footer {justify-content:flex-end}
</style>
