<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ShieldCheck } from '@lucide/vue'
import { rolloutLabels } from '../i18n/fleetRollout'
import { stickVersion } from '../firmwareVersion'
import { writeJSON } from '../api/client'

type Device = { id: string; name: string; address?: string; online?: boolean; authorized?: boolean }
type Policy = {
  revision: number; ids: string[] | null; stage: string; index: number; reason?: string
  epoch?: number; next?: number; since?: number; queue?: string[]; stable_seconds?: number
}
const props = defineProps<{ devices: Device[] }>()
const emit = defineEmits<{ refresh: [] }>()
const { locale } = useI18n()
const t = (key: keyof typeof rolloutLabels) => rolloutLabels[key][locale.value.startsWith('zh') ? 0 : 1]
const policy = ref<Policy>()
const selected = ref<string[]>([])
const draft = ref(false)
const saving = ref(false)
const error = ref(false)
const conflict = ref(false)
const acknowledge = ref(false)
const active = computed(() => ['next', 'submit', 'observe'].includes(policy.value?.stage ?? ''))
const paused = computed(() => policy.value?.stage === 'paused')
const rows = computed(() => [...props.devices, ...selected.value.filter(id => !props.devices.some(d => d.id === id))
  .map((id): Device => ({ id, name: '…' + id.slice(-8), online: false }))])
const invalid = computed(() => rows.value.some(d => selected.value.includes(d.id) && (!d.authorized || !d.online)))
const progress = computed(() => {
  const p = policy.value
  if (!p) return ''
  const labels: Record<string, string> = {
    off: t('off'), waiting: t('waitingForAStableRelease'),
    next: t('waitingForAnIdleDevice'), submit: t('submitting'),
    observe: t('verifyingVersionAndRegistration'),
    paused: t('paused'), done: t('rolloutComplete')
  }
  return [labels[p.stage], p.epoch && stickVersion(p.epoch), active.value && p.queue?.length && (p.index + 1) + '/' + p.queue.length].filter(Boolean).join(' · ')
})
const steps = computed(() => {
  const p = policy.value
  if (!p?.queue?.length || error.value) return []
  return p.queue.map((id, index) => {
    const name = rows.value.find(d => d.id === id)?.name || '…' + id.slice(-8)
    const current = index === p.index
    const observing = current && p.stage === 'observe' && !!p.since
    const done = index < p.index
    const state = done ? t('stable') : !current ? t('queued') : paused.value ? t('paused')
      : observing ? t('confirmed') : p.stage === 'observe' ? t('pendingReceipt')
      : p.stage === 'submit' ? t('submitting') : t('waitingForAnIdleDevice')
    return { id, name, state, current, done, observing, elapsed: p.stable_seconds ?? 0, duration: index === 0 ? 120 : 45 }
  })
})
const detail = computed(() => {
  const reasons: Record<string, string> = {
    maintenanceWindow:t('maintenanceWindow'),maintenanceBusy:t('maintenanceBusy'),
    unknown: t('unknownSubmissionCheckTheVersion'),
    changed: t('deviceBindingVersionOrRelease'),
    current: t('noNewerStableRelease'),
    grant: t('renewUpdatePermission'),
    offline: t('offlineOrStaleDevice'),
    system_health: t('systemHealthRisk'),
    call: t('callInProgress'), registration: t('awaitingRegistration'),
    operator: t('remainingInstallsStoppedSubmittedInstalls'),
    receipt: t('matchingReceiptUnavailable'),
    storage: t('checkThePolicyFileAnd'),
    source: t('stableReleaseUnavailableOrMissing'),
    signature: t('downloadOrVerificationFailed'),
    preview: t('devicePreviewFailed'),
    space: t('insufficientSpaceOrMissingRetention'),
    timeout: t('recoveryTimedOut'),
    rollback: t('rollbackDetected')
  }
  const p = policy.value
  const id = p?.queue?.[p.index]
  const device = id && (paused.value || active.value) ? rows.value.find(d => d.id === id)?.name : ''
  return [device, reasons[p?.reason ?? ''], p?.next && t('nextCheck') + new Date(p.next * 1000).toLocaleString(locale.value)].filter(Boolean).join(' · ')
})
let timer: ReturnType<typeof setInterval>
let request = 0
async function send(action: string) {
  const n = ++request
  const status = action === 'rollout_status'
  if (!status) saving.value = true
  try {
    const result = await writeJSON('/api/v1/nodes/rustsimhub-transport', 'POST', {
      action, ...(!status && { rollout: { revision: policy.value?.revision, ids: selected.value, acknowledge: acknowledge.value } })
    }, 200, undefined, 12000) as Policy
    if (n !== request) return
    if (status && draft.value && policy.value?.revision !== result.revision) {
      conflict.value = true
      return
    }
    if (!status || !draft.value || ['submit','next','observe'].includes(result.stage)) {
      selected.value = [...(result.ids ?? [])]
      draft.value = conflict.value = acknowledge.value = false
    }
    if (policy.value && (policy.value.index !== result.index || policy.value.stage !== result.stage || (!policy.value.since && result.since))) emit('refresh')
    policy.value = result
    error.value = false
  } catch { if (n === request) error.value = true }
  finally { if (!status) saving.value = false }
}
function select(id: string, first = false) {
  const rest = selected.value.filter(v => v !== id)
  selected.value = first ? [id, ...rest] : selected.value.includes(id) ? rest : [...rest, id]
  draft.value = true
  acknowledge.value = false
}
function reload() {
  draft.value = conflict.value = false
  emit('refresh')
  void send('rollout_status')
}
onMounted(() => {
  void send('rollout_status')
  timer = setInterval(() => { if (!saving.value && !document.hidden) void send('rollout_status') }, 10000)
})
onUnmounted(() => { request++; clearInterval(timer) })
</script>

<template>
  <section v-if="devices.length || policy?.ids?.length || error" class="rollout hub-rule">
    <div class="row">
      <strong><ShieldCheck :size="18" />{{t('backgroundRollout')}}</strong>
      <span role="status" :class="paused ? 'hub-warn' : 'badge'">{{progress}}</span>
    </div>
    <p>{{t('nasChecksStableReleasesEvery')}}</p>
    <small>{{t('currentDevicesAreSkippedRollback')}}</small>
    <small v-if="detail">{{detail}}</small>
    <ol v-if="steps.length" class="steps" :aria-label="t('backgroundRollout')">
      <li v-for="(step,i) in steps" :key="step.id" class="unit" :aria-current="step.current ? 'step' : undefined">
        <small>{{ i === 0 ? t('firstDevice') : '#' + (i + 1) }}</small>
        <b>{{ step.name }}</b>
        <small :class="{badge:step.done}">{{ step.state }}</small>
        <template v-if="step.observing">
          <progress :max="step.duration" :value="step.elapsed" :aria-label="step.state" />
          <small>{{step.elapsed}} / {{step.duration}} s</small>
        </template>
      </li>
    </ol>
    <small v-if="steps.length">{{t('evidence')}}</small>
    <div v-for="d in rows" :key="d.id" class="row unit">
      <label>
        <input class="ui-switch" type="checkbox" :checked="selected.includes(d.id)"
          :disabled="!policy || saving || active || conflict || (!selected.includes(d.id) && (!d.authorized || !d.online))"
          @change="select(d.id)" />
        <span>{{d.name}}<small v-if="d.address && d.address!==d.name">{{d.address}}</small></span>
      </label>
      <small v-if="!d.online">{{t('offline')}}</small>
      <small v-else-if="!d.authorized">{{t('grantAccessInSimPairing')}}</small>
      <span v-else-if="(active ? policy?.queue?.[0] : selected[0])===d.id" class="badge">{{t('firstDevice')}}</span>
      <button v-else-if="selected.includes(d.id)" type="button" :disabled="saving || active || conflict" @click="select(d.id,true)">{{t('makeFirst')}}</button>
    </div>
    <p v-if="error || conflict" class="hub-warn" role="alert">{{t('couldNotReadOrSave')}}</p>
    <label v-if="paused && selected.length">
      <input v-model="acknowledge" class="ui-check" type="checkbox" />
      {{t('iCheckedTheOutcomeAnd')}}
    </label>
    <div class="row actions">
      <button v-if="!active" class="primary" type="button" :disabled="!policy || saving || conflict || invalid || (paused ? !!selected.length && !acknowledge : !draft)"
        @click="send('rollout_save')">{{selected.length ? t('saveAndEnable') : t('disableRollout')}}</button>
      <button v-if="!draft && policy && ['waiting','done'].includes(policy.stage)" type="button" :disabled="saving" @click="send('rollout_check')">{{t('checkNow')}}</button>
      <button v-if="active || (policy?.ids?.length && !paused)" type="button" :disabled="saving" @click="send('rollout_pause')">{{t('pauseRollout')}}</button>
      <button type="button" :disabled="saving" @click="reload">{{draft ? t('discardChanges') : t('refresh')}}</button>
    </div>
  </section>
</template>

<style scoped>
.steps{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,155px),1fr));list-style:none;gap:.55rem;margin:0;padding:0}
.steps li{min-width:0;overflow-wrap:anywhere;font-size:.86rem}
.steps li[aria-current]{border-color:var(--accent)}
.steps progress{display:block;width:100%;height:.45rem;margin:.4rem 0;accent-color:var(--accent)}
.rollout { display:grid; gap:12px; padding-block:16px; color:var(--text); }
.row, strong, label { display:flex; align-items:center; gap:10px; min-width:0; }
.row { justify-content:space-between; flex-wrap:wrap; }
.unit { padding:10px 12px; background:var(--surface); border:1px solid var(--border); border-radius:var(--radius-control); }
label { cursor:pointer; font-size:14px; overflow-wrap:anywhere; }
small,p { display:block; color:var(--muted); line-height:1.55; font-size:13px; margin:0; }
.badge { color:var(--accent); font-size:13px; font-weight:650; }
.actions { justify-content:flex-start; }
button { cursor:pointer; border-radius:var(--radius-control); padding:8px 12px; color:var(--text); background:var(--surface); border:1px solid var(--border); }
button.primary { background:var(--accent); color:var(--on-accent); }
button:disabled { cursor:default; opacity:.55; }
input[type=checkbox]:not(.ui-switch) { height:18px; width:18px; flex-shrink:0; }
</style>
