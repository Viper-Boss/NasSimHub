<script setup lang="ts">
import { computed, inject, onBeforeUnmount, onMounted, ref, type Ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowUpRight, Cpu, HardDrive, MemoryStick, RefreshCw, RadioTower, Server, Thermometer } from '@lucide/vue'
import { getNKNNetworkPeers, type NKNNetworkPeers, type NKNNetworkStatus } from '../api/client'
import { systemMetricsState, modemInterface } from '../state/systemMetrics'
import { sessionState } from '../state/session'
import { hubVersion } from '../firmwareVersion'
import OrbitalEarth from './OrbitalEarth.vue'

const {t} = useI18n()
const status = inject<Ref<NKNNetworkStatus | null>>('hubNetwork',ref(null))
const admin = computed(() => sessionState.role === 'admin')
const version = hubVersion(import.meta.env.VITE_MODEMDECK_BUILD_ID)
const state = computed(() => status.value?.settings.enabled === false ? 'disabled' : status.value?.runtime.state || 'offline')
const peers = ref<NKNNetworkPeers | null>(null)
const pending = ref(false)
const failed = ref(false)
const windows = computed(() => [
  {label:t('homesim.nknBadge.daily'),value: peers.value?.active_24h},
  {label:t('homesim.nknBadge.monthly'),value: peers.value?.active_month},
  {label:t('homesim.nknBadge.registered'),value: peers.value?.active_90d}
])
let retry: number | undefined
let disposed = false
async function refresh(allowRetry = true) {
  if (!admin.value || pending.value || document.hidden) return
  window.clearTimeout(retry)
  pending.value = true
  failed.value = false
  try {
    const next = await getNKNNetworkPeers('summary')
    if (disposed) return
    const previous = peers.value
    for (const key of ['active_24h','active_month','active_90d'] as const) {
      if (next[key] == null) failed.value = true
    }
    peers.value = {
      ...next,
      active_24h: next.active_24h ?? previous?.active_24h ?? null,
      active_month: next.active_month ?? previous?.active_month ?? null,
      active_90d: next.active_90d ?? previous?.active_90d ?? null,
    }
  } catch { failed.value = true }
  finally {
    pending.value = false
    if (!disposed && failed.value && allowRetry) retry = window.setTimeout(() => refresh(false), 10000)
  }
}
function requestRefresh() { void refresh() }
let timer: number | undefined
onMounted(() => {
  void refresh()
  timer = window.setInterval(refresh, 120000)
  document.addEventListener('visibilitychange', requestRefresh)
})
onBeforeUnmount(() => {
  disposed = true
  window.clearTimeout(retry)
  window.clearInterval(timer)
  document.removeEventListener('visibilitychange', requestRefresh)
})

const metrics = computed(() => systemMetricsState.available ? systemMetricsState.metrics : null)
const host = computed(() => systemMetricsState.metrics?.host ?? metrics.value)
const sample = computed(() => metrics.value && systemMetricsState.history.at(-1))
function bytes(n: number | undefined | null) {
  if (n == null || !Number.isFinite(n)) return '—'
  const i = Math.min(4, Math.max(0, Math.floor(Math.log2(Math.max(1,n))/10)))
  return +(n/1024**i).toFixed(i > 0 ? 1 : 0) + ' ' + ['B','KB','MB','GB','TB'][i]
}
const rate = (n: number | null | undefined) => n == null ? '—' : bytes(n)+'/s'
const meters = computed(() => {
  const m = host.value
  const usage = (total: number, free: number) => {
    const used = bytes(total-free)
    const capacity = bytes(total)
    return (used.split(' ')[1] === capacity.split(' ')[1] ? used.split(' ')[0] : used)+' / '+capacity
  }
  return [
    { label:'CPU', icon: Cpu, value:m?.cores ? m.cpu_usage_percent : null, hue:'var(--accent)', detail:m?.cores ? [m.cores+' '+t('dashboard.metricsCoresUnit'),m.cpu_current_mhz ? m.cpu_current_mhz+' MHz' : ''].filter(Boolean).join(' · ') : '—' },
    { label:t('runtimeStatus.memory'), icon:MemoryStick, value:m?.memory_total_bytes ? m.memory_used_percent : null, hue:'var(--success)', detail:m?.memory_total_bytes ? usage(m.memory_total_bytes,m.memory_available_bytes) : '—' },
    { label:t('runtimeStatus.storage'), icon: HardDrive, value:m?.flash_total_bytes ? m.flash_used_percent : null, hue:'var(--purple)', detail:m?.flash_total_bytes ? usage(m.flash_total_bytes,m.flash_free_bytes) : '—' }
  ]
})
const uptime = computed(() => {
  const sec = host.value?.host_uptime_seconds
  if (!sec) return '—'
  const days = Math.floor(sec/86400)
  return (days ? days+t('runtimeStatus.dayUnit')+' ' : '') +
    Math.floor(sec/3600%24)+t('runtimeStatus.hourUnit')+' '+Math.floor(sec/60%60)+t('runtimeStatus.minuteUnit')
})
</script>

<template>
  <div class="insights">
    <section class="orbit-card">
      <OrbitalEarth class="earth" :active="admin && state === 'active'" />
      <header>
        <RadioTower :size="18" />
        <h2>{{ admin ? t('homesim.nknBadge.title') : t('workspaceRedesign.communication') }}</h2>
        <span v-if="admin" class="state" :class="state">{{ t('homesim.nknBadge.state_'+state) }}</span>
      </header>
      <template v-if="admin">
        <div class="counts">
          <div v-for="item in windows" :key="item.label">
            <span>{{ item.label }}</span>
            <b>{{ item.value?.toLocaleString() ?? (pending ? '…' : '—') }}</b>
          </div>
        </div>
        <footer>
          <span v-if="failed">{{ t('homesim.nknNetwork.fetchFailed') }}</span>
          <span v-else-if="pending && !peers">{{ t('common.loading') }}</span>
          <span v-else>{{ t(peers?.statistics_scope === 'onchain_topic_subscribers' ? 'homesim.nknNetwork.onChain' : 'homesim.nknNetwork.directoryTitle') }}</span>
          <button type="button" :disabled="pending" :aria-label="t('homesim.nknNetwork.refresh')" :title="t('homesim.nknNetwork.refresh')" @click="requestRefresh"><RefreshCw :size="14" /></button>
        </footer>
      </template>
      <template v-else>
        <strong>NasSimHub</strong>
        <RouterLink to="/messages">{{ t('shell.messages') }} <ArrowUpRight :size="16"/></RouterLink>
      </template>
    </section>
    <section class="host-card">
      <header>
        <Server :size="17"/><h2>{{ t('runtimeStatus.title') }}</h2>
        <span v-if="version" class="host-version" :title="'NasSimHub ' + version">{{ version }}</span>
        <small v-if="host?.cpu_temp_celsius != null"><Thermometer :size="15"/>{{ +host.cpu_temp_celsius.toFixed(1) }} °C</small>
        <RouterLink to="/?item=overview" :title="t('dashboard.overview')" :aria-label="t('dashboard.overview')"><ArrowUpRight :size="18"/></RouterLink>
      </header>
      <div class="meters">
        <article v-for="meter in meters" :key="meter.label" :style="{ '--tone': meter.hue, '--value': meter.value ?? 0 }">
          <span><component :is="meter.icon" :size="16"/>{{ meter.label }}</span>
          <b>{{ meter.value == null ? '—' : Math.round(meter.value) }}<em v-if="meter.value != null">%</em></b>
          <div class="scale"><i :style="{width:Math.min(100,Math.max(0, meter.value || 0))+'%'}" /></div>
          <small>{{ meter.detail }}</small>
        </article>
      </div>
      <footer v-if="host">
        <span>{{ t('runtimeStatus.uptime') }} {{ uptime }}</span>
        <span v-if="metrics" class="throughput" :title="modemInterface(metrics)?.name"><i>↓</i> {{ rate(sample?.rxRate) }} <i>↑</i> {{ rate(sample?.txRate) }}</span>
      </footer>
      <footer v-else role="status">{{ systemMetricsState.available ? t('common.loading') : t('dashboard.metricsUnavailable') }}</footer>
    </section>
  </div>
</template>

<style scoped>
.insights {display:grid;grid-template-columns:minmax(0,1.13fr) minmax(0,1fr);gap:16px}
section {display:flex;flex-direction:column;justify-content:space-between;gap:17px;min-width:0;min-height:218px;padding:20px 22px;border:1px solid var(--border);border-radius:var(--radius-surface);background:var(--surface);box-shadow:var(--panel-highlight)}
header,footer,small,article span,a {display:flex;align-items:center;gap:8px}
header>svg {color:var(--accent)}
h2 {font-size:16px;font-weight:650}
.host-version {font-size:12px;font-weight:550;color:var(--muted-strong);font-variant-numeric:tabular-nums;white-space:nowrap}
.host-card header {flex-wrap:wrap;row-gap:4px}
header small {margin-left:auto;gap:3px}
header a,button {width:28px;height:28px;display:grid;place-items:center;color:inherit;background:transparent;border-radius:8px}
header a {margin-left:auto;color:var(--muted);margin-right:-5px}
header small+a {margin-left:0}
header a:hover,button:hover {background:#71b6ff25;color:var(--accent)}
footer {font-size:12px;line-height:1.5;min-height:23px;flex-wrap:wrap;gap:2px 8px}
.orbit-card {isolation:isolate;overflow:hidden;position:relative;color:#f1f9ff;background:radial-gradient(ellipse at 85% 100%,#15459988,transparent 65%),linear-gradient(112deg,#0d2347,#0a1c3a 60%,#0d2249);border-color:#245083;container-type:inline-size}
.earth {position:absolute;z-index:-2;right:-7%;top:50%;transform:translateY(-50%);width:62%;min-width:250px;max-width:355px;pointer-events:none}
.orbit-card::after {content:'';position:absolute;inset:0;z-index:-1;background:linear-gradient(90deg,#0e2244 4%,#0d2041cc 32%,transparent 70%)}
.orbit-card header>svg {color:#71dfff}
.state {display:inline-flex;align-items:center;gap:6px;color:#adc6ec;padding:3px 9px;border-radius:16px;background:#a9bcea12;font-size:12px}
.state::before {content:'';width:6px;height:6px;background:currentColor;border-radius:50%}
.active {color:#62edc3;background:#14c0971c}
.joining {color:#ffc67b}
.error {color:#ff9b9b}
.counts {display:flex;gap:clamp(12px,5cqw,47px);flex-wrap:wrap;max-width:77%;text-shadow:0 1px 6px #031632}
.counts div {display:grid;gap:5px}
.counts span,.orbit-card footer {font-size:12px;color:#b3cbea}
.counts b,strong {font-size:clamp(26px,6cqw,39px);line-height:1.15;font-weight:600}
.orbit-card footer {margin-bottom:-3px;gap:4px}
.host-card footer {border-top:1px solid var(--border);padding-top:12px;justify-content:space-between}
.host-card footer,small,.meters span {color:var(--muted);font-size:12px}
.meters {display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:5%}
article {display:grid;gap:6px;align-content:start}
.meters span {color:var(--muted-strong);gap:5px;font-size:13px}
article svg {color:var(--tone)}
article b {font-size:27px;line-height:1.2;font-weight:600}
em {font-style:normal;font-size:15px;color:var(--muted);margin-left:3px}
.scale {height:5px;background:var(--border);border-radius:4px;margin-block:2px}
.scale i {display:block;height:100%;border-radius:inherit;background:var(--tone);transition:width .4s}
.throughput {color:var(--muted-strong)}
.throughput i {font-style:normal;color:var(--success);font-weight:700}
.throughput i+i {margin-left:8px;color:var(--accent)}
@container (max-width: 430px) {
  .earth {right:-20%;width:76%}
  .counts {gap:14px;max-width:95%}
  .orbit-card::after {background:linear-gradient(90deg,#0d2041 5%,#0d2041ab 59%,transparent)}
}
@container dashboard (max-width: 890px) {
  .insights {grid-template-columns:minmax(0,1fr)}
  section {min-height:192px;padding:16px;gap:14px}
  .earth {max-width:305px;right:-4%}
}
@container dashboard (max-width: 480px) {
  section {min-height:172px}
  .earth {right:-21%;max-width:280px}
  .meters {gap:10px}
  .meters small,.host-card footer {font-size:11px}
  article b {font-size:23px}
}
</style>
