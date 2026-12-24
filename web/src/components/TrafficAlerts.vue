<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { NetworkUsage } from '../api/types'
import type { NetworkRate } from '../utils/networkRate'
import { defaults, preferenceKey, readLimits, trafficWarnings, validLimits, type Limits } from './trafficAlerts'

const props = defineProps<{ scope: string; id: string; month?: NetworkUsage; rate?: NetworkRate; stale?: boolean }>()
const { locale } = useI18n()
const zh = computed(() => locale.value.startsWith('zh'))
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
      {{ zh ? '本卡流量提醒' : 'SIM usage alerts' }}
      <input class="ui-switch" type="checkbox" :disabled="busy" :checked="settings.enabled"
        @change="apply({ ...settings, enabled: !settings.enabled })">
    </label>
    <small v-if="temporary">{{ zh ? '无法保存，仅本次查看有效。' : 'Storage unavailable. Changes apply to this view only.' }}</small>
    <template v-if="settings.enabled">
      <p v-if="summary.month" role="alert">{{ zh ? '本月收发已达' : 'Monthly usage reached' }} {{ settings.monthMiB }} MiB</p>
      <p v-if="lastPeak && !stale" role="alert">
        {{ lastPeak }} · {{ zh ? '收发速率达到' : 'Traffic reached' }} {{ settings.peakMbps }} Mbps
        <button v-if="!summary.peak" type="button" @click="lastPeak = ''">{{ zh ? '知道了' : 'Dismiss' }}</button>
      </p>
      <small v-if="stale">{{ zh ? '采样过期，暂停判断。' : 'Stale data. Alerts paused.' }}</small>
      <small v-else-if="summary.month === null && summary.peak === null">{{ zh ? '等待流量和速率采样。' : 'Waiting for usage and rate samples.' }}</small>
      <small v-else-if="summary.month === null">{{ zh ? '尚无本月流量读数。' : 'Monthly usage unavailable.' }}</small>
      <small v-else-if="summary.peak === null">{{ zh ? '等待连续的速率采样。' : 'Waiting for consecutive rate samples.' }}</small>
      <details>
        <summary>{{ zh ? '提醒阈值' : 'Thresholds' }} · {{ settings.monthMiB || '—' }} MiB / {{ settings.peakMbps || '—' }} Mbps</summary>
        <form @submit.prevent="apply(draft)">
          <label>{{ zh ? '本月总量' : 'Monthly total' }} (MiB)
            <input type="number" v-model.number="draft.monthMiB" min="0" max="10000000" step="1" required>
          </label>
          <label>{{ zh ? '突增速率' : 'Peak rate' }} (Mbps)
            <input type="number" v-model.number="draft.peakMbps" min="0" max="10000000" step="1" required>
          </label>
          <small>{{ zh ? '填 0 关闭单项，至少保留一项。' : 'Use 0 to disable one threshold. Keep at least one active.' }}</small>
          <button type="submit" class="secondary-button" :disabled="!validLimits(draft) || busy">{{ zh ? '应用' : 'Apply' }}</button>
        </form>
      </details>
      <small>{{ zh ? '按 NAS 上报的收发合计，仅在本页提醒。' : 'Uses combined traffic reported by the NAS. Alerts appear only here.' }}</small>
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
