<script setup lang="ts">
import { standbyWords } from '../i18n/standbyWords'
import SelectControl from './SelectControl.vue'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { fixtureMode, writeJSON } from '../api/client'
import { requestConfirmation } from '../state/confirmation'
import { exportPlan, parsePlan, standbyRequest, type StandbyRoute, type StandbyMode } from '../state/standbyPlan'

const props = defineProps<{ devices: Parameters<typeof exportPlan>[0]; disabled: boolean }>()
const emit = defineEmits<{ refresh: [] }>()
const {locale} = useI18n()
const copyText = computed(() => standbyWords(locale.value))
const plans = ref<StandbyRoute[]>([])
const selected = ref('')
const row = computed(() => plans.value.find(r => r.certificate === selected.value))
const bound = computed(() => props.devices.find(d => [d.paths.wifi, d.paths.usb].some(r => r?.certificate.toLowerCase() === selected.value)))
const direction = ref<StandbyMode>('takeover')
const verified = ref('')
const isolated = ref(false), idle = ref(false), revoked = ref(false)
const checked = ref(false)
let generation = 0
let timer: number | undefined
const confirmed = computed(() => isolated.value && idle.value && revoked.value && !!verified.value)

const running = ref(false)
const expanded = ref(false)
function toggle(e: Event) {
  expanded.value=(e.target as HTMLDetailsElement).open
  if (!expanded.value) reset()
}
const locked = computed(() => props.disabled || fixtureMode || running.value)
const stage = ref<'idle'|'verified'|'saved'|'invalid'|'unknown'|'failed'>('idle')
const code = ref('')
const permissions = computed(() => [
  row.value?.calls && (copyText.value.calls),
  row.value?.sync_sms && (copyText.value.sync),
  row.value?.send_sms && (copyText.value.send)
].filter(Boolean).join(' · ') || (copyText.value.status))
function reset() {
  generation++
  window.clearTimeout(timer)
  code.value = verified.value = ''
  checked.value = isolated.value = idle.value = revoked.value = false
  stage.value = 'idle'
}
watch([selected, direction], reset, { flush: 'sync' })
onScopeDispose(reset)
function download() {
  if (locked.value) return
  try {
    const url = URL.createObjectURL(new Blob([exportPlan(props.devices)],{type:'application/json'}))
    const a = document.createElement('a')
    a.href=url
    a.download='nassimhub-standby.json'
    a.click()
    setTimeout(()=>URL.revokeObjectURL(url),3000)
  } catch { stage.value='invalid' }
}
async function load(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  input.value=''
  if (!file || locked.value) return
  running.value=true
  reset()
  plans.value=[]
  selected.value=''
  try {
    if (file.size>16384) throw Error()
    plans.value=parsePlan(await file.text())
    selected.value=plans.value[0]!.certificate
  } catch { stage.value='invalid' }
  finally { running.value=false }
}
async function run(claim: boolean) {
  const item = row.value
  if (!expanded.value || locked.value || bound.value || !item ||
      (stage.value === 'unknown' && !checked.value) ||
      (claim && (stage.value !== 'verified' || !confirmed.value || !/^\d{6}$/.test(code.value)))) return
  if (!claim) reset()
  const current = generation
  running.value = true
  try {
    if (claim && !await requestConfirmation({title:copyText.value[direction.value] + ' · ' + item.address, message:permissions.value + ' · ' + copyText.value.boundary})) return
    if (current !== generation || !expanded.value || props.disabled || bound.value || item !== row.value) return
    const proof = {ticket:verified.value,isolated:isolated.value,revoked:revoked.value,idle:idle.value}
    const body = standbyRequest(item,direction.value,claim ? {code:code.value,proof} : undefined)
    code.value = verified.value = ''
    window.clearTimeout(timer)
    const res = await writeJSON('/api/v1/nodes/rustsimhub-transport','POST',body,200,undefined,32000) as {
      verified?: boolean; ticket?: string; device?: { paths?: { wifi?: {certificate?: string} } }
    }
    if (claim) {
      if (res.device?.paths?.wifi?.certificate?.toLowerCase() !== item.certificate) throw Error()
      emit('refresh')
      if (current === generation) stage.value = 'saved'
    } else if (current === generation) {
      if (res.verified !== true || !res.ticket) throw Error()
      verified.value = res.ticket
      stage.value = 'verified'
      timer = window.setTimeout(reset, 300000)
    }
  } catch {
    if (current === generation) stage.value = claim ? 'unknown' : 'failed'
    if (claim) emit('refresh')
  } finally { code.value=''; running.value=false }
}
</script>
<template>
  <details class="standby" @toggle="toggle">
    <summary class="ui-disclosure-summary">{{ copyText.title }}</summary>
    <template v-if="expanded">
    <p>{{ copyText.hint }}</p>
    <p class="boundary">{{ copyText.boundary }}</p>
    <div class="rsh-row">
      <button v-for="mode in (['takeover','failback'] as const)" :key="mode" type="button" :aria-pressed="direction === mode" :disabled="locked" @click="direction=mode">{{ copyText[mode] }}</button>
    </div>
    <div class="rsh-row">
      <button type="button" :disabled="locked || !devices.some(d=>d.paths.wifi)" @click="download">{{ copyText.export }}</button>
      <label>{{ copyText.import }}<input type="file" accept=".json" :disabled="locked" @change="load" /></label>
    </div>
    <p v-if="stage==='invalid'" role="alert">{{ copyText.invalid }}</p>
    <template v-if="row">
      <label>{{copyText.choose}}
        <SelectControl v-model="selected" :label="copyText.choose" :options="plans.map(r=>({value:r.certificate,label:r.address+' · '+r.certificate.slice(0,10)}))" :disabled="locked" />
      </label>
      <p>{{permissions}} · {{ copyText.off }}</p>
      <p v-if="stage==='saved'" role="status">{{ copyText.success }}</p>
      <p v-else-if="bound" role="status">{{ bound.online ? copyText.live : copyText.offline }} · {{ copyText.local }}</p>
      <template v-else>
        <button type="button" :disabled="locked || (stage==='unknown' && !checked)" @click="run(false)">{{ copyText.check }}</button>
        <p v-if="stage==='failed'" role="alert">{{copyText.failed}}</p>
        <p v-if="stage==='unknown'" role="alert">{{ copyText.unknown }}</p>
        <label v-if="stage==='unknown'" class="condition"><input v-model="checked" type="checkbox" class="ui-check" />{{ copyText.unknownCheck }}</label>
        <form v-if="stage==='verified'" @submit.prevent="run(true)">
          <p>{{copyText.verified}} {{copyText.expiry}}</p>
          <label class="condition"><input v-model="isolated" type="checkbox" class="ui-check" required :disabled="locked" />{{copyText.isolated}}</label>
          <label class="condition"><input v-model="idle" type="checkbox" class="ui-check" required :disabled="locked" />{{copyText.idle}}</label>
          <label class="condition"><input v-model="revoked" type="checkbox" class="ui-check" required :disabled="locked" />{{copyText.revoked}}</label>
          <label>{{copyText.code}}<input v-model="code" type="password" autocomplete="off" inputmode="numeric" required maxlength="6" pattern="[0-9]{6}" :disabled="locked"/></label>
          <button type="submit" class="primary" :disabled="locked || !confirmed || code.length!==6">{{copyText.accept}}</button>
        </form>
      </template>
    </template>
    </template>
  </details>
</template>
<style scoped>
.standby label,.standby form {display:grid;gap:8px;min-width:0}
.standby .condition {display:flex;align-items:flex-start;line-height:1.5}
.standby .boundary {padding:9px;border-inline-start:3px solid var(--accent);background:var(--accent-soft)}
.standby [aria-pressed=true] {color:var(--accent-strong);background:var(--accent-soft)}
.standby input:not([type=checkbox]) {max-width:100%;width:100%}
.standby p {overflow-wrap:anywhere}
.standby [role=alert] {color:var(--danger)}
</style>
