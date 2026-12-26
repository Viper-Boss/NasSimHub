<script setup lang="ts">
import NodeStability from './NodeStability.vue'
import { thermalWords } from '../i18n/thermalWords'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RefreshCw } from '@lucide/vue'
import { fixtureMode, writeJSON } from '../api/client'
import { elapsed, imsText, vitalsWords, warnings } from '../i18n/fleetVitals'
import { readModuleRoutes } from '../state/moduleContacts'
import { sessionState } from '../state/session'
import { bootstrapResource } from '../state/workspace'
import { thermalTrend } from '../state/thermalTrend'
import { vitalSeries, type Metric } from '../state/vitalSeries'
import { lineDisplayLabel } from '../utils/lineIdentity'

const { locale } = useI18n()
const words = computed(() => vitalsWords(locale.value))
const account = computed(() => sessionState.role === 'admin' && sessionState.status === 'authenticated' && !fixtureMode ? sessionState.userID : '')
const nodes = ref(readModuleRoutes(null))
const failed = ref(false)
const loading = ref(false)
const selected = ref('')
const options = computed(() => [...nodes.value].map(([id, row], i) => {
  const line = bootstrapResource.data?.lines.find(l => l.device_imei === id && l.iccid === row.iccid && !l.module_only)
  const name = line ? lineDisplayLabel(line) : words.value.node + ' ' + (i + 1) + (row.ip ? ' · ' + row.ip : '')
  return { id, name, ...row.vitals, alert: warnings(row.vitals, locale.value) }
}))
const node = computed(() => options.value.find(row => row.id === selected.value) ?? options.value[0])
const heat = computed(()=>node.value && thermalTrend(node.value))
const copyText = computed(() => thermalWords(locale.value))
const charts = computed(() => {
  const w = words.value
  const names: Record<Metric,string> = {
    cpu: 'CPU', memory: w.memory, free: w.free, temperature: w.temperature, signal: w.signal, rsrp: w.rsrp
  }
  return (Object.keys(names) as Metric[]).map(key => ({
    key, name: names[key], series: vitalSeries(node.value?.history ?? [],key)
  }))
})
const clock = (at: string | number) => new Date(at).toLocaleString(locale.value, {month:'short', day:'numeric', hour:'2-digit', minute:'2-digit', second:'2-digit'})
function label(value: number | undefined | null, key: Metric) {
  if (value == null) return '—'
  if (key === 'rsrp') return value + ' dBm'
  return Number(value.toFixed(1)) + (key === 'free' ? ' MiB' : key === 'temperature' ? ' °C' : '%')
}
const probing = ref('')
const probeFailed = ref('')
async function checkVoice() {
  const current = node.value
  if (!current?.registered || probing.value || !current.epoch) return
  probing.value = current.id
  probeFailed.value = ''
  try {
    await writeJSON('/api/v1/nodes/rustsimhub-transport','POST',{action:'refresh_ims',id:current.id,ims_epoch:current.epoch},200,undefined,12000)
    for(let i=0;i<5 && account.value && current.id===node.value?.id;i++){
      await new Promise(resolve=>window.setTimeout(resolve,2000))
      if(probing.value!==current.id) break
      await refresh()
      if(node.value?.checked!==current.checked && node.value?.ims!=='checking') break
    }
  } catch { probeFailed.value=current.id } finally {probing.value=''}
}
let request: AbortController | undefined
async function refresh() {
  if (!account.value || document.hidden || request) return
  const current = request = new AbortController()
  loading.value = true
  try {
    const data = await writeJSON('/api/v1/nodes/rustsimhub-transport','POST',{action:'list'},200,current.signal,12000)
    if (current.signal.aborted) return
    nodes.value = readModuleRoutes(data,true)
    failed.value = false
  } catch {
    if (!current.signal.aborted) {
      failed.value = true
      nodes.value = readModuleRoutes(null)
    }
  } finally {
    if (request === current) {request = undefined; loading.value = false}
  }
}
watch(account,(id,_,cleanup) => {
  if (!id) return
  void refresh()
  const interval = window.setInterval(refresh,20000)
  document.addEventListener('visibilitychange',refresh)
  cleanup(() => {
    window.clearInterval(interval)
    document.removeEventListener('visibilitychange',refresh)
    probing.value=''
    request?.abort()
    request = undefined
    nodes.value = readModuleRoutes(null)
    selected.value = ''
    failed.value = loading.value = false
  })
},{immediate:true})
</script>

<template>
 <section v-if="account && (node || failed || loading)" class="hub-card vitals">
  <div class="hub-row hub-between">
    <h3>{{ words.title }}</h3>
    <button class="hub-btn" type="button" :disabled="loading" @click="refresh"><RefreshCw :size="14" />{{ failed ? words.retry : words.refresh }}</button>
  </div>
  <p v-if="failed" role="alert" class="hub-warn">{{ words.failed }}</p>
  <p v-else-if="!node">{{ words.wait }}</p>
  <template v-else>
    <div class="vital-nodes" role="group" :aria-label="words.select">
      <button v-for="row in options" :key="row.id" type="button" :aria-pressed="row.id===node.id" @click="selected=row.id">
        <b>{{ row.name }}</b>
        <small :class="row.alert ? 'hub-warn' : 'hub-good'">{{ row.alert || words.quiet }}</small>
      </button>
    </div>
    <div class="hub-row vital-labels">
      <strong>{{ node.name }}</strong>
      <span v-if="node.active">{{ words.online }} {{ elapsed(node.online, locale) }}</span>
      <span v-if="node.active" :title="words.ims">IMS · {{ imsText(node.ims,locale) }}</span>
      <span v-else class="hub-warn">{{ words.offline }} · {{ words.stale }}</span>
      <span v-if="node.roaming">{{ words.roaming }}</span>
      <time v-if="node.checked && node.ims!=='checking'" :datetime="node.checked">{{ clock(node.checked) }}</time>
      <button v-if="node.registered" class="hub-btn" :disabled="!!probing" @click="checkVoice">
        <RefreshCw :size="14" />{{ probing===node.id ? words.checking : words.probe }}
      </button>
    </div>
    <NodeStability v-if="node.stability" :key="node.id" :diagnostics="node.stability" expanded />
    <p v-if="probeFailed===node.id" role="alert" class="hub-tip hub-warn">{{ words.retryProbe }}</p>
    <p v-if="node.ims==='no_imsa'" class="hub-tip">{{ words.interfaceHint }}</p>
    <p v-if="node.alert" class="hub-tip hub-warn">{{ words.danger }} · {{ node.alert }}</p>
    <div v-if="heat && (heat.level==='critical' || heat.level==='hot' || heat.sustained)" class="heat" role="status">
      <strong v-if="heat.level==='critical'">{{copyText.critical}}</strong>
      <strong v-else-if="heat.level==='hot'">{{copyText.hot}}</strong>
      <span v-if="heat.sustained">{{copyText.risk}} {{heat.minutes}} {{copyText.delta}} {{heat.change}} °C</span>
      <small v-if="heat.sustained">{{copyText.hint}}</small>
    </div>
    <small v-if="node.history.length">{{ clock(node.history[0]!.at) }} – {{ clock(node.history.at(-1)!.at) }} · {{ words.sampled }} {{ node.history.length }}</small>
    <div class="vital-series">
      <div v-for="chart in charts" :key="chart.key" class="vital-chart" :class="chart.key">
        <div class="hub-row hub-between">
          <span>{{ chart.name }}</span>
          <strong>{{ label(chart.series?.last,chart.key) }}</strong>
        </div>
        <template v-if="chart.series">
          <svg viewBox="0 0 280 58" role="img" :aria-label="chart.name">
            <path class="vital-grid" d="M3 4H277 M3 29H277 M3 53H277"/>
            <path :d="chart.series.path" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"/>
            <circle v-for="(dot,i) in chart.series.dots" :key="i" :cx="dot.x" :cy="dot.y" :r="i===chart.series.dots.length-1?2.6:1" fill="currentColor">
              <title>{{ clock(dot.at) }} · {{ label(dot.value,chart.key) }}</title>
            </circle>
          </svg>
          <small>{{ words.range }} · {{ label(chart.series.min,chart.key) }} / {{ label(chart.series.max,chart.key) }}</small>
        </template>
        <p v-else>{{ words.noSamples }}</p>
      </div>
    </div>
    <small>{{ words.hint }}</small>
  </template>
 </section>
</template>
<style scoped>
.heat {display:grid;gap:4px;padding:12px;border-radius:12px;border:1px solid currentColor;color:var(--warning, #d78d26);font-size:13px}
.vitals {display:grid;gap:14px;min-width:0}
.vital-nodes,.vital-series {display:grid;grid-template-columns:repeat(auto-fit,minmax(min(215px,100%),1fr));gap:10px}
.vital-nodes button,.vital-chart {border:1px solid var(--border);border-radius:14px;padding:12px;min-width:0;text-align:left;background:var(--surface-subtle);color:var(--text);overflow-wrap:anywhere}
.vital-nodes button {display:grid;gap:5px;cursor:pointer}
.vital-nodes button[aria-pressed=true] {border-color:var(--accent);background:color-mix(in srgb,var(--accent) 9%,transparent)}
.vital-labels {font-size:13px;overflow-wrap:anywhere}
.vital-chart {display:grid;align-content:space-between;font-size:13px;font-variant-numeric:tabular-nums}
.vital-chart strong {font-size:16px}
.vital-chart svg {margin:8px 0;display:block;width:100%;color:var(--accent-strong)}
.vital-grid {fill:none;stroke:var(--border);stroke-dasharray:3 3}
.vital-chart.temperature svg {color:var(--warning)}
.vital-chart.signal svg {color:var(--success)}
.vital-chart.rsrp svg {color:var(--accent)}
.vital-chart.memory svg {color:#a38bed}
</style>
