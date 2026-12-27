<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowDown, ArrowUp, Plus, RefreshCw, Save, Send, Trash2 } from '@lucide/vue'
import { fixtureMode, type ForwarderChannel } from '../../api/client'
import SelectControl from '../SelectControl.vue'
import { ApiError } from '../../api/types'
import { history, readPolicy, simulate, writePolicy, type Delivery, type History, type Policy, type Plan, type Rule } from '../../api/forwarding'
import { bootstrapResource, lineKey, lineLabel } from '../../state/workspace'
import { traceHint } from '../../i18n/forwardTrace'
import { routingLabels } from './forwardingLabels'

const props = defineProps<{ page: 'destinations' | 'rules' | 'history'; channels: ForwarderChannel[]; loaded: boolean }>()
const emit = defineEmits<{ busy: [boolean]; test: [string] }>()
const { t, locale } = useI18n()
const l = computed(() => routingLabels(locale.value))
const policy = ref<Policy>()
const baseline = ref('')
const dirty = computed(() => !!policy.value && JSON.stringify(policy.value) !== baseline.value)
const busy = ref(false)
const error = ref('')
const notice = ref('')
const conflict = ref(false)
const expanded = ref(-1)
const sample = ref({ line_id: '', sender: '', content: '' })
const plan = ref<Plan>()
const note=(key:string)=>traceHint(locale.value,key)
let sampleGeneration=0
const report = ref<History>()
const filter = ref<Delivery['state'] | ''>('')
const resend = ref<Delivery>()
const lines = computed(() => {
  const source = bootstrapResource.data
  return [...new Map([...(source?.line_catalog || []), ...(source?.lines || [])].map(line => [lineKey(line), lineLabel(line)])).entries()]
})
const enabled = computed(() => props.channels.filter(item => item.enabled && item.events.includes('sms')))
const label = (id: string) => props.channels.find(item => item.id === id)?.name || l.value.noChannel
const missing = (id: string) => id && !enabled.value.some(item => item.id === id)
const fmt = (value: number) => new Date(value * 1000).toLocaleString(locale.value, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })
const actions = ['notice', 'masked', 'full', 'drop'] as const
const states = ['queued','sending','retry','sent','failed','unknown','expired','cancelled','dropped'] as const
const unmatchedOptions = computed(() => [{value:'drop',label:l.value.actions.drop},{value:'all',label:l.value.all}])
const categoryOptions = computed(() => [{value:'',label:t('common.all')}, ...Object.entries(l.value.categories).map(([value,label]) => ({value,label}))])
const actionOptions = computed(() => actions.map(value => ({value,label:l.value.actions[value]})))
const stateOptions = computed(() => [{value:'',label:t('common.all')}, ...states.map(value => ({value,label:l.value[value]}))])
function lineOptions(empty:string,selected='') {
  const options = [{value:'',label:empty}, ...lines.value.map(([value,label]) => ({value,label}))]
  if (selected && !options.some(option => option.value === selected))
    options.push({value:selected,label:t('telegram.unknownLine')+' · '+selected.slice(-6)})
  return options
}
function channelOptions(selected:string,primary?:string) {
  const options = [{value:'',label:primary === undefined ? l.value.choose : t('common.none'),disabled:false},
    ...enabled.value.map(ch => ({value:ch.id,label:ch.name || ch.type,disabled:ch.id === primary}))]
  if (missing(selected)) options.push({value:selected,label:l.value.noChannel,disabled:true})
  return options
}
const visible = computed(() => report.value?.rows.filter(row => !filter.value || row.state === filter.value) ?? [])
const health = computed(() => props.channels.map(ch => {
  const results = (report.value?.rows ?? []).filter(row => row.target === ch.id || row.failed_primary === ch.id)
    .map(row => row.failed_primary === ch.id ? 'failed' : row.state)
  const sent = results.filter(state => state === 'sent').length
  const total = sent + results.filter(state => state === 'failed').length
  return { id: ch.id, name: ch.name, last: results[0], sent, total, rate: total ? Math.round(100 * sent / total) : 0 }
}))
const reason = (row: Delivery) => l.value.reasons[row.reason as keyof typeof l.value.reasons]
const tooLong = (value: string, bytes: number) => new TextEncoder().encode(value).length > bytes
const invalid = computed(() => !policy.value || !props.loaded || !Number.isInteger(policy.value.ttl_minutes) ||
  policy.value.ttl_minutes < 5 || policy.value.ttl_minutes > 1440 || policy.value.rules.some(r =>
    !r.name.trim() || tooLong(r.name,96) || tooLong(r.keyword,256) || tooLong(r.sender,128) ||
    (r.action !== 'drop' && (!r.target || r.target === r.backup || (r.enabled && (missing(r.target) || missing(r.backup)))))))
watch(busy, value => emit('busy',value), { flush: 'sync' })
watch([sample,policy,() => props.channels], () => { sampleGeneration++;plan.value = undefined; notice.value = ''; if (!conflict.value) error.value = '' }, { deep: true, flush: 'sync' })

function setPolicy(value: Policy) {
  policy.value = value
  baseline.value = JSON.stringify(value)
  expanded.value = -1
  conflict.value = false
}
async function changePolicy(action: 'read' | 'save' | 'test') {
  if (busy.value) return
  error.value = ''
  notice.value = ''
  if (action !== 'read' && invalid.value) { error.value = l.value.required; return }
  busy.value = true
  try {
    if (action === 'read') setPolicy(await readPolicy())
    else if (action === 'test') {
      plan.value = undefined
      const started=sampleGeneration
      const result=await simulate(policy.value!,sample.value,props.channels)
      if(sampleGeneration===started)plan.value=result
    } else if (!fixtureMode && !conflict.value && dirty.value) {
      setPolicy(await writePolicy(policy.value!))
      notice.value = t('common.saved')
    }
  } catch (cause) {
    if (action === 'save' && cause instanceof ApiError && cause.status === 409) {
      conflict.value = true
      error.value = l.value.conflict
    } else error.value = action === 'test' ? l.value.badSample :
      action === 'save' ? l.value.saveError : l.value.error
  } finally { busy.value = false }
}

function addRule() {
  if (!policy.value || policy.value.rules.length >= 32) return
  const rules = policy.value.rules
  expanded.value = rules.length
  rules.push({
    name: l.value.rule + ' ' + (rules.length + 1), enabled: false, action: enabled.value.length ? 'notice' : 'drop',
    target: enabled.value[0]?.id || '', backup: '', priority: false, category: '', line_id: '', sender: '', keyword: ''
  })
}
function updateAction(rule: Rule) {
  if (rule.action === 'drop') {
    rule.target = ''
    rule.backup = ''
    rule.priority = false
  } else if (!rule.target) rule.target = enabled.value[0]?.id || ''
}
function move(index: number, offset: number) {
  const rules = policy.value!.rules
  const [rule] = rules.splice(index,1)
  if (rule && offset) rules.splice(index+offset,0,rule)
  expanded.value = offset ? index+offset : -1
}

let timer: ReturnType<typeof setInterval> | undefined
async function loadHistory(retry?: Delivery) {
  if (busy.value || (retry && (fixtureMode || !retry.can_retry))) return
  busy.value = true
  error.value = ''
  try {
    report.value = await history(retry)
    resend.value = undefined
  } catch {
    error.value = retry ? l.value.changed : l.value.error
    resend.value = undefined
    if (retry) report.value = undefined
  } finally { busy.value = false }
}

watch(() => props.page, page => {
  clearInterval(timer)
  error.value = ''
  notice.value = ''
  resend.value = undefined
  if (page === 'rules' && !policy.value) void changePolicy('read')
  if (page === 'history') {
    void loadHistory()
    timer = setInterval(() => {
      if (document.visibilityState === 'visible' && !resend.value && !error.value && report.value?.rows.some(row =>
        ['queued','sending','retry'].includes(row.state))) void loadHistory()
    }, 8000)
  }
}, { immediate: true })
onBeforeUnmount(() => clearInterval(timer))
</script>

<template>
  <section class="routing">
    <p v-if="fixtureMode" class="muted">{{ t('homesim.navigation.demoHint') }}</p>
    <p v-if="error" role="alert">{{ error }}</p>
    <p v-if="notice" role="status" class="ok">{{ notice }}</p>
    <template v-if="page === 'rules'">
      <div class="bar">
        <span class="muted">{{ l.order }}</span>
        <button class="secondary-button" type="button" :disabled="busy" @click="changePolicy('read')">
          <RefreshCw :size="15" />{{ dirty ? l.reload : t('common.refresh') }}
        </button>
      </div>
      <fieldset v-if="policy" :disabled="busy" class="routing">
        <div class="card">
          <div class="fields">
            <label>{{ l.fallback }}<SelectControl v-model="policy.unmatched" :label="l.fallback" :options="unmatchedOptions" :disabled="busy" /></label>
            <label>{{ l.ttl }}<input v-model.number="policy.ttl_minutes" type="number" min="5" max="1440" /></label>
          </div>
          <small>{{ l.scope }}</small>
        </div>
        <article v-for="(rule,i) in policy.rules" :key="i" class="card">
          <div class="bar">
            <button class="summary" type="button" :aria-expanded="expanded === i" @click="expanded = expanded === i ? -1 : i">
              <b>{{ i+1 }}</b><strong>{{ rule.name }}</strong>
              <span>{{ rule.enabled ? l.actions[rule.action] : t('homesim.forwarder.disabled') }}</span>
            </button>
            <div class="group">
              <button class="icon-button" :aria-label="l.up" :disabled="!i" @click="move(i,-1)"><ArrowUp :size="16" /></button>
              <button class="icon-button" :aria-label="l.down" :disabled="i+1 === policy.rules.length" @click="move(i,1)"><ArrowDown :size="16" /></button>
              <button class="icon-button remove" :aria-label="l.remove" @click="move(i,0)"><Trash2 :size="16" /></button>
            </div>
          </div>
          <p v-if="rule.enabled && (missing(rule.target) || missing(rule.backup))" role="alert">{{ l.unavailable }}</p>
          <div v-if="expanded === i" class="fields">
            <label>{{ l.name }}<input v-model="rule.name" autocomplete="off" /></label>
            <label>{{ l.category }}<SelectControl v-model="rule.category" :label="l.category" :options="categoryOptions" :disabled="busy" /></label>
            <label>{{ l.line }}<SelectControl v-model="rule.line_id" :label="l.line" :options="lineOptions(t('common.all'),rule.line_id)" :disabled="busy" /></label>
            <label>{{ l.sender }}<input v-model.trim="rule.sender" autocomplete="off" spellcheck="false" /></label>
            <label>{{ l.keyword }}<input v-model.trim="rule.keyword" autocomplete="off" spellcheck="false" /></label>
            <label>{{ l.action }}<SelectControl v-model="rule.action" :label="l.action" :options="actionOptions" :disabled="busy" @change="updateAction(rule)" /></label>
            <template v-if="rule.action !== 'drop'">
              <label>{{ l.primary }}<SelectControl v-model="rule.target" :label="l.primary" :options="channelOptions(rule.target)" :disabled="busy" @change="rule.backup === rule.target && (rule.backup = '')"  /></label>
              <label>{{ l.backup }}<SelectControl v-model="rule.backup" :label="l.backup" :options="channelOptions(rule.backup,rule.target)" :disabled="busy" /></label>
              <small v-if="rule.action === 'masked'" class="span">{{ l.mask }}</small>
              <small v-if="rule.backup" class="span">{{ l.standby }}</small>
            </template>
            <div class="group span">
              <label class="check"><input v-model="rule.enabled" class="ui-check" type="checkbox" />{{ t('homesim.forwarder.enabled') }}</label>
              <label v-if="rule.action !== 'drop'" class="check"><input v-model="rule.priority" class="ui-check" type="checkbox" />{{ l.priority }}</label>
            </div>
          </div>
        </article>
        <div class="bar">
          <button type="button" class="secondary-button" :disabled="policy.rules.length >= 32" @click="addRule"><Plus :size="16" />{{ l.add }}</button>
          <small v-if="dirty">{{ l.dirty }}</small>
          <button type="button" class="primary-button" :disabled="!loaded || fixtureMode || conflict || !dirty" @click="changePolicy('save')">
            <Save :size="16" />{{ t('common.save') }}
          </button>
        </div>
        <p v-if="conflict" role="alert">{{ l.conflict }}</p>
        <article class="card">
          <strong>{{ l.sample }}</strong><small>{{ l.sampleHint }}</small>
          <div class="fields">
            <label>{{ l.sampleLine }}<SelectControl v-model="sample.line_id" :label="l.sampleLine" :options="lineOptions(t('common.none'))" :disabled="busy" /></label>
            <label>{{ l.sampleSender }}<input v-model="sample.sender" autocomplete="off" /></label>
            <label class="span">{{ l.sampleBody }}<textarea v-model="sample.content" rows="2" autocomplete="off" spellcheck="false"></textarea></label>
          </div>
          <button type="button" class="secondary-button simulate" :disabled="!loaded || !sample.content.trim()" @click="changePolicy('test')">{{ l.sample }}</button>
          <div v-if="plan" class="result" role="status">
            <strong>{{ l.simulated }} · {{ plan.rule ? policy.rules[plan.rule-1]?.name : l.unmatched }}</strong>
            <span>{{ l.categories[plan.category] }} · {{ l.actions[plan.action] }} {{ plan.priority ? ' · ' + l.priority : '' }}</span>
            <span v-if="plan.action !== 'drop'">{{ plan.targets.map(label).join(' / ') || l.noTarget }} · {{ plan.ttl_minutes }} min</span>
            <small v-if="plan.backup">{{ l.backup }} · {{ label(plan.backup) }}</small>
            <p v-if="plan.ownership" :class="{'trace-warning':plan.ownership==='node_gated'||plan.paused}">{{note(plan.ownership)}} {{plan.paused?note('paused'):''}}</p>
            <p v-if="plan.repeated" class="trace-warning">{{note('risk')}}</p>
            <ol v-if="plan.checks?.length" class="rule-trace">
             <li v-for="step in plan.checks" :key="step.rule" :class="{'first-hit':step.decision==='match'}">
              <b>{{step.rule}} · {{policy.rules[step.rule-1]?.name}}</b>
              <span>{{note(step.decision)}}{{step.repeated?' · '+note('repeated'):''}}</span>
             </li>
            </ol>
            <small>{{note('conditions')}}</small>
          </div>
        </article>
      </fieldset>
    </template>

    <template v-if="page === 'history'">
      <div class="bar">
        <span v-if="report" class="muted">{{ report.running ? l.live : l.paused }} · {{ report.durable ? l.encrypted : l.memory }}</span>
        <button type="button" class="secondary-button" :disabled="busy" @click="loadHistory()"><RefreshCw :size="14" />{{ t('common.refresh') }}</button>
      </div>
      <template v-if="report">
        <p v-if="report.overflows" role="alert">{{ l.capacity }} · {{ report.overflows }}</p>
        <article v-if="health.length" class="card">
          <strong>{{ l.health }}</strong>
          <small>{{ l.ratio }}</small>
          <div v-for="ch in health" :key="ch.id" class="bar row">
            <div class="stack">
              <strong>{{ ch.name }}</strong><small>{{ ch.last ? l.last + ' · ' + l[ch.last] : l.noData }}</small>
            </div>
            <div class="group">
              <b v-if="ch.total">{{ ch.rate }}% <small>({{ ch.sent }}/{{ ch.total }})</small></b>
              <button type="button" class="secondary-button" :disabled="busy" @click="emit('test',ch.id)">{{ l.check }}</button>
            </div>
          </div>
        </article>
        <article class="card">
          <div class="bar">
            <strong>{{ l.history }}</strong>
            <SelectControl v-model="filter" :label="l.history" :options="stateOptions" :disabled="busy" class="filter" @change="resend = undefined" />
          </div>
          <small>{{ l.historyHint }}</small>
          <small v-if="!visible.length">{{ l.noHistory }}</small>
          <div v-for="row in visible" :key="row.id" class="row stack">
            <div class="bar">
              <strong>{{ row.target ? label(row.target) : l.actions[row.action] }} {{ row.backup_used ? ' · ' + l.backup : '' }}</strong>
              <span :class="{ ok: row.state === 'sent', warn: ['failed','unknown'].includes(row.state) }">{{ l[row.state] }} {{ reason(row) ? ' · ' + reason(row) : '' }}</span>
            </div>
            <small>{{ fmt(row.created) }} · {{ l.categories[row.category] }} · {{ l.actions[row.action] }} · {{ l.attempts }} {{ row.attempts }}</small>
            <small v-if="row.next">{{ l.next }} {{ fmt(row.next) }}</small>
            <div v-if="row.can_retry" class="bar">
              <small>{{ l.expiry }} {{ fmt(row.expires) }}</small>
              <button v-if="resend?.id !== row.id" class="secondary-button" :disabled="fixtureMode || busy" @click="resend = row">{{ l.resend }}</button>
              <template v-else>
                <small class="warn">{{ l.caution }}</small>
                <div class="group">
                  <button class="secondary-button" :disabled="busy" @click="resend = undefined">{{ t('common.cancel') }}</button>
                  <button class="primary-button" :disabled="fixtureMode || busy" @click="loadHistory(row)"><Send :size="14" />{{ l.confirm }}</button>
                </div>
              </template>
            </div>
          </div>
        </article>
      </template>
    </template>
    <small v-if="busy" role="status">{{ t('common.loading') }}</small>
  </section>
</template>

<style scoped>
.routing, .card, .fields, label, .stack, .result { display: grid; min-width: 0; gap: 12px; grid-template-columns: minmax(0,1fr); }
.routing { font-size: .88rem; line-height: 1.5; overflow-wrap: anywhere; }
fieldset, p { margin: 0; border: 0; padding: 0; }
.card { padding: clamp(12px,2vw,18px); border: 1px solid var(--border); border-radius: 14px; background: var(--surface); }
.fields { grid-template-columns: repeat(auto-fit,minmax(min(100%,245px),1fr)); }
label, .stack, .result { gap: 6px; }
.span { grid-column: 1/-1; }
.group,.bar,.check,.summary { display: flex; align-items: center; gap: 9px; flex-wrap: wrap; }
.bar { justify-content: space-between; }
.bar > .muted, .summary { flex: 1 1 155px; text-align: start; }
.summary { color: var(--text); background: transparent; padding: 0; }
.summary b,.summary span,.result { padding: 4px 10px; border-radius: 9px; background: var(--accent-soft); color: var(--accent-strong); }
.result { padding: 12px; }
.summary span,small,.muted { font-size: .8rem; }
small,.muted { color: var(--muted); }
.ok { color: var(--success); }
.warn,[role=alert],.remove { color: var(--danger-strong); }
.row { border-top: 1px solid var(--border); padding-block-start: 12px; }
.simulate { justify-self: start; }
.rule-trace{list-style:none;padding:0;margin:6px 0;border:1px solid var(--border);border-radius:10px}
.rule-trace li{display:flex;gap:8px;justify-content:space-between;align-items:center;flex-wrap:wrap;padding:9px 12px;font-size:.85rem;overflow-wrap:anywhere}
.rule-trace li+li{border-top:1px solid var(--border)}
.rule-trace .first-hit{background:var(--accent-soft);color:var(--accent-strong)}
.trace-warning{color:var(--warning,var(--danger));font-weight:600}
input:not([type=checkbox]),textarea {
  width: 100%; min-width: 0; padding: 10px 12px; color: var(--text); background: var(--surface-subtle);
  border: 1px solid var(--border); border-radius: 10px; font-size: .86rem; resize: vertical;
}
.filter { width: min(100%,160px); }
</style>
