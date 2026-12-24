<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { get, writeJSON, gateway } from '../api/client'
import { hubBase } from '../api/hubExtras'
import { carrierText } from '../i18n/carrierQuery'
import { readingFor } from '../utils/simAssets'
import SelectControl from './SelectControl.vue'

type Query = 'balance' | 'usage'
interface Schedule {
  revision: number
  menu: { number: string; balance: string; usage: string }
  binding: string
  paused: boolean
  policy: { enabled: boolean; days: number; query: Query; last: number; result: string }
}
const props = defineProps<{line: string}>()
const emit = defineEmits<{received: []}>()
const { locale } = useI18n()
const t = (en: string) => carrierText(locale.value, en)
const value = ref<Schedule>()
const query = ref<Query>('balance')
const days = ref('7')
const busy = ref(false)
const error = ref(false)
const url = computed(() => hubBase + '/carrier-query?line=' + encodeURIComponent(props.line))
let generation = 0

function apply(data: Schedule) {
  value.value = data
  query.value = data.policy.query || 'balance'
  days.value = String(data.policy.days || 7)
  error.value = false
}

async function load() {
  const id = generation
  busy.value = true
  try {
    const data = await get(url.value) as Schedule
    if (id === generation) apply(data)
  } catch { if (id === generation) error.value = true }
  finally { if (id === generation) busy.value = false }
}

async function save(enabled: boolean) {
  const data = value.value
  if (!data || busy.value) return
  const id = generation
  busy.value = true
  try {
    const updated = await writeJSON(url.value, 'PUT', {
      revision: data.revision, enabled, days: Number(days.value), query: query.value, binding: data.binding
    }, 200) as Schedule
    if (id === generation) apply(updated)
  } catch { if (id === generation) error.value = true }
  finally { if (id === generation) busy.value = false }
}

watch(() => props.line, (line, _, cleanup) => {
  generation++
  value.value = undefined
  void load()
  let previous = ''
  let scanning = false
  const id = generation
  const timer = window.setInterval(async () => {
    const data = value.value
    if (scanning || busy.value || document.hidden || !data?.policy.enabled || !data.menu.number) return
    scanning = true
    try {
      const page = await gateway.listMessages({line_id: line, peer: data.menu.number, limit: 15})
      const latest = page.items.find(m => readingFor(m, line, data.menu.number))
      if (id === generation && latest && previous !== String(latest.id)) {
        previous = String(latest.id)
        emit('received')
      }
    } catch { /* A missed refresh does not change the saved schedule. */ }
    finally { scanning = false }
  }, 60000)
  cleanup(() => { generation++; window.clearInterval(timer) })
}, {immediate:true})
</script>

<template>
  <section class="query-box">
    <div class="query-row">
      <strong>{{ t('Scheduled carrier SMS') }}</strong>
      <span>{{ value?.paused ? t('Paused') : value?.policy.enabled ? t('Enabled') : t('Off') }}</span>
      <button class="secondary-button" :disabled="busy" @click="load">{{ t('Refresh') }}</button>
    </div>
    <p v-if="error" role="alert">{{ t('Settings changed or unavailable. Refresh and check the SIM.') }}</p>
    <template v-if="value">
      <template v-if="value.binding">
        <div class="query-row">
          <SelectControl :label="t('Query')" :model-value="query" :options="[{value:'balance',label:t('Balance')},{value:'usage',label:t('Allowance or data')}]" @update:model-value="query = $event === 'usage' ? 'usage' : 'balance'" />
          <SelectControl v-model="days" :label="t('Interval')" :options="[{value:'7',label:t('Every 7 days')},{value:'1',label:t('Daily')}]" />
          <code>{{ value.menu[query] }} → {{ value.menu.number }}</code>
        </div>
        <p>{{ t('One SMS per interval between 09:00 and 20:00 gateway time. Charges may apply. Regional commands vary. Only explicit balances and remaining data or minutes are parsed.') }}</p>
      </template>
      <p v-else>{{ t('Check registration, SIM, carrier and SMS permissions. No queries while roaming or unidentified.') }}</p>
      <p v-if="value.policy.last">{{ t('Last attempt') }} {{ new Date(value.policy.last * 1000).toLocaleString(locale) }} ·
        {{ value.policy.result === 'submitted' ? t('Submitted. Check the reply.') : value.policy.result === 'unknown' ? t('Unconfirmed. Check sent messages before re-enabling.') : t('Acknowledged') }}
      </p>
      <p v-if="value.paused">{{ t('Check gateway automation, the current SIM and recent submissions.') }}</p>
      <div class="query-row">
        <button v-if="value.binding" class="primary-button" :disabled="busy || error" @click="save(true)">{{ t('Confirm scheduled SMS') }}</button>
        <button v-if="value.policy.enabled" class="secondary-button" :disabled="busy" @click="save(false)">{{ t('Disable queries') }}</button>
      </div>
    </template>
  </section>
</template>

<style scoped>
.query-box{display:grid;gap:10px;padding:14px;background:var(--surface-subtle);border:1px solid var(--border);border-radius:12px;font-size:13px}
.query-row{display:flex;align-items:center;gap:10px;flex-wrap:wrap}
.query-box p,.query-row span{color:var(--muted);margin:0;line-height:1.6}
.query-row code{color:var(--accent)}
.query-box p[role=alert]{color:var(--danger)}
</style>
