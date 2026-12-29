<script setup lang="ts">
import RadioEvidence from './RadioEvidence.vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { HeartPulse } from '@lucide/vue'
import { healthWords, statusLabel, wear, type Stability } from '../state/nodeStability'

const props = defineProps<{ diagnostics: Stability; expanded?: boolean }>()
const { locale } = useI18n()
const zh = computed(() => locale.value.startsWith('zh'))
const words = computed(() => healthWords(zh.value))
const link = computed(() => props.diagnostics.availability)
const health = computed(() => {
  const report = props.diagnostics.system_health
  return link.value?.state==='online' && report?.schema===1 && report.age_seconds<=150 ? report : undefined
})
const label = (code?:string) => statusLabel(code,zh.value)
const clock = (date:string) => Number.isFinite(Date.parse(date)) ? new Date(date).toLocaleString(locale.value) : '—'
const alert = computed(() => link.value?.state==='offline' || link.value?.state==='stale' || health.value?.boot==='critical' || health.value?.storage==='critical')
</script>

<template>
  <details v-if="link" class="node-stability" :open="expanded || alert">
    <summary class="ui-disclosure-summary">
      <HeartPulse :size="16" aria-hidden="true" />
      <strong>{{words.title}}</strong>
      <span :class="{warn:alert}">{{ label(diagnostics.layers?.management || link.state) }}</span>
      <span v-if="health">{{words.boot}} · {{label(health.boot)}} · {{words.storage}} · {{label(health.storage)}}</span>
    </summary>
    <RadioEvidence v-if="diagnostics.layers" :layers="diagnostics.layers" :incidents="diagnostics.incidents" :health="health" />
    <p v-if="link.reason && link.state!=='updating'" role="status">
      {{label(link.reason)}} {{words.failed}} {{link.failures}}
      <template v-if="link.since"> · {{clock(link.since)}}</template>
      <template v-if="link.next_probe"> · {{words.nextProbe}} {{clock(link.next_probe)}}</template>
      <template v-if="link.last_path"> · {{words.lastLink}} {{label(link.last_path)}}</template>
    </p>
    <p v-if="link.last_recovery">{{clock(link.last_recovery)}} · {{ label(link.reconnected_by) }} · {{words.outage}} {{link.outage_seconds}} s</p>
    <dl v-if="health">
      <div><dt>{{words.shutdown}}</dt><dd>{{label(health.last_shutdown)}} <template v-if="health.last_shutdown!=='unknown'">· {{health.last_shutdown==='incomplete'?'≥ ':''}}{{health.shutdown_seconds}} s</template></dd>
      <small v-if="health.blocked_unit && !['unknown', 'none'].includes(health.blocked_unit)">{{words.lastUnit}} · {{health.blocked_unit}}</small></div>
      <div><dt>{{words.recovery}}</dt><dd>{{label(health.recovery)}} · {{health.attempts}} {{words.attempts}}</dd></div>
      <div><dt>{{words.wear}}</dt><dd>{{wear(health.life_time_a,zh)}} / {{wear(health.life_time_b,zh)}}</dd>
      <small>{{words.eol}} · {{ label(['unknown','normal','warning','critical'][health.pre_eol]) }}</small></div>
      <div><dt>{{words.writes}}</dt><dd>{{health.write_mb}} MiB</dd><small>I/O {{words.errors}} {{health.io_errors}} {{health.read_only?(words.readonly):''}}</small></div>
    </dl>
    <p v-else-if="link.state==='online'">{{words.missing}}</p>
  </details>
</template>

<style scoped>
.node-stability{min-width:0;margin:.65rem 0;padding:.65rem .85rem;background:color-mix(in srgb,currentColor 4%,transparent);border:1px solid color-mix(in srgb,currentColor 11%,transparent);border-radius:12px;font-size:.84rem}
summary{cursor:pointer;display:flex;align-items:center;flex-wrap:wrap;gap:.35rem .65rem}
summary::after{content:'⌄';margin-left:auto}
details[open]>summary::after{transform:rotate(180deg)}
summary svg{color:var(--accent,currentColor)}
dl{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,148px),1fr));gap:1rem;margin:.9rem 0 .25rem}
dt,small{opacity:.76;font-size:.78rem}
dd{margin:.2rem 0;font-weight:600;font-variant-numeric:tabular-nums}
p,small,dd{overflow-wrap:anywhere}
p{margin:.6rem 0 0;line-height:1.6}
.warn{color:var(--danger,currentColor);font-weight:700}
</style>
