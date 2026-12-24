<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ChevronRight } from '@lucide/vue'
import { usageWord } from '../i18n/usageAndSpace'
import { useI18n } from 'vue-i18n'
import type { NetworkUsage } from '../api/types'
import type { NetworkRate } from '../utils/networkRate'
import { defaults, preferenceKey, readLimits, trafficWarnings, validLimits, type Limits } from './trafficAlerts'

const props = defineProps<{ scope: string; id: string; month?: NetworkUsage; rate?: NetworkRate; stale?: boolean }>()
const { locale } = useI18n()
const key = ref('')
const settings = ref(defaults())
const draft = ref(defaults())
const busy = ref(false)
const temporary = ref(false)
const lastPeak = ref('')
watch(() => props.stale, stale => { if (stale) lastPeak.value = '' })
const summary = computed(() => trafficWarnings(settings.value, props.id,
  props.stale ? undefined : props.month, props.stale ? undefined : props.rate))

watch(() => props.scope, async (scope, _, cleanup) => {
  let retired = false
  cleanup(() => { retired = true })
  busy.value = true
  settings.value = defaults()
  draft.value = defaults()
  key.value = ''
  lastPeak.value = ''
  temporary.value = false
  try {
    const target = await preferenceKey(scope)
    if (retired) return
    if (target) {
      settings.value = readLimits(target)
      draft.value = { ...settings.value }
      key.value = target
    } else temporary.value = true
  } catch {
    if (!retired) temporary.value = true
  } finally {
    if (!retired) busy.value = false
  }
}, { immediate: true })

watch(() => summary.value.peak, peak => {
  if (peak) lastPeak.value = new Date().toLocaleTimeString(locale.value)
})

function apply(next: Limits) {
  if (busy.value || !validLimits(next)) return
  settings.value = { ...next }
  draft.value = { ...next }
  lastPeak.value = summary.value.peak ? new Date().toLocaleTimeString(locale.value) : ''
  if (!key.value) return
  try {
    localStorage.setItem(key.value, JSON.stringify(next))
    temporary.value = false
  } catch { temporary.value = true }
}
</script>

<template>
  <section class="alerts">
    <label class="toggle">
      {{ usageWord(locale, 'alerts') }}
      <input class="ui-switch" type="checkbox" :disabled="busy" :checked="settings.enabled"
        @change="apply({ ...settings, enabled: !settings.enabled })">
    </label>
    <small v-if="temporary">{{ usageWord(locale, 'storage') }}</small>
    <template v-if="settings.enabled">
      <p v-if="summary.month" role="alert">{{ usageWord(locale, 'monthly') }} {{ settings.monthMiB }} MiB</p>
      <p v-if="lastPeak && !stale" role="alert">
        {{ lastPeak }} · {{ usageWord(locale, 'reached') }} {{ settings.peakMbps }} Mbps
        <button v-if="!summary.peak" type="button" @click="lastPeak = ''">{{ usageWord(locale, 'dismiss') }}</button>
      </p>
      <small v-if="stale">{{ usageWord(locale, 'stale') }}</small>
      <small v-else-if="summary.month === null && summary.peak === null">{{ usageWord(locale, 'waiting') }}</small>
      <small v-else-if="summary.month === null">{{ usageWord(locale, 'usageMissing') }}</small>
      <small v-else-if="summary.peak === null">{{ usageWord(locale, 'speedMissing') }}</small>
      <details>
        <summary class="ui-disclosure-summary"><ChevronRight class="ui-disclosure-summary__chevron" :size="15" aria-hidden="true" />{{ usageWord(locale, 'thresholds') }} · {{ settings.monthMiB || '—' }} MiB / {{ settings.peakMbps || '—' }} Mbps</summary>
        <form @submit.prevent="apply(draft)">
          <label>{{ usageWord(locale, 'usage') }} (MiB)
            <input type="number" v-model.number="draft.monthMiB" min="0" max="10000000" step="1" required>
          </label>
          <label>{{ usageWord(locale, 'speed') }} (Mbps)
            <input type="number" v-model.number="draft.peakMbps" min="0" max="10000000" step="1" required>
          </label>
          <small>{{ usageWord(locale, 'hint') }}</small>
          <button type="submit" class="secondary-button" :disabled="!validLimits(draft) || busy">{{ usageWord(locale, 'apply') }}</button>
        </form>
      </details>
      <small>{{ usageWord(locale, 'where') }}</small>
    </template>
  </section>
</template>

<style scoped>
.alerts { display: grid; gap: 8px; margin-top: 12px; font-size: 13px; overflow-wrap: anywhere }
.toggle { display: flex; gap: 8px; align-items: center; justify-content: space-between; font-weight: 600 }
.alerts p { margin: 0; padding: 9px; border-radius: var(--radius-sm); background: var(--surface-subtle); color: light-dark(#a64613,#ffc281) }
.alerts p button { background: transparent; border: none; color: var(--accent-strong); cursor: pointer }
.alerts small { color: var(--muted); font-size: 12px }
.alerts summary { cursor: pointer; color: var(--accent-strong) }
.alerts form { display: grid; gap: 8px; grid-template-columns: repeat(auto-fit,minmax(min(120px,100%),1fr)); margin-top: 10px }
.alerts form label { display: grid; gap: 4px; min-width: 0 }
.alerts form small { grid-column: 1/-1 }
.alerts form input { width: 100%; min-width: 0; padding: 7px; color: var(--text); background: var(--surface-subtle); border: 1px solid var(--border); border-radius: var(--radius-sm) }
</style>
