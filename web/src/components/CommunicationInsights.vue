<script setup lang="ts">
import { useCommunicationLabels } from './workspace/communicationLabels'
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ChartColumn, ChevronRight, MessageSquare, Phone, RefreshCw, Search, X } from '@lucide/vue'
import { fixtureMode, gateway, get } from '../api/client'
import { messageThreadRoute } from '../router/messageRoute'
import { sessionState } from '../state/session'
import { lineForKey, lineLabel } from '../state/workspace'
import { formatDateTime, formatDuration } from '../utils/format'
import { groupedPhone } from '../utils/homesimDisplay'
import { homeTime } from './workspace/communicationTime'
import { annualReport, readHistory, searchHistory, withTranscripts, type HistoryRow, type TranscriptNote } from './workspace/communicationHistory'
import OverlayDialog from './OverlayDialog.vue'
import { hubBase } from '../api/hubExtras'
import SelectControl from './SelectControl.vue'

const copy = useCommunicationLabels()
const router = useRouter()
const records = shallowRef<HistoryRow[]>([])
const currentYear = new Date().getFullYear()
const year = ref(String(currentYear))
const query = ref('')
const kind = ref('')
const filterYear = ref('')
const line = ref('')
const limit = ref(20)
const busy = ref(false)
const progress = ref(0)
const note = ref<HistoryRow>()
const transcriptError = ref(false)
const canReadNotes = computed(() => !fixtureMode && sessionState.status === 'authenticated' && sessionState.role === 'admin')
const types = computed(() => [
  { value: '', label: copy.value.allTypes }, { value: 'message', label: copy.value.messages },
  { value: 'call', label: copy.value.phone },
  ...(canReadNotes.value ? [{ value: 'transcript', label: copy.value.transcript }] : [])
])
const error = ref('')
const loaded = ref('')
let generation = 0
const years = computed(() => [...new Set([currentYear, ...records.value.map(row => new Date(row.date).getFullYear())])]
  .sort((a, b) => b - a).map(y => ({ value: String(y), label: copy.value.year(y) })))
const lines = computed(() => [...new Set(records.value.map(row => row.line).filter(Boolean))].map(value => {
  const item = lineForKey(value)
  return { value, label: item ? lineLabel(item) : value }
}))
const source = computed(() => line.value ? records.value.filter(row => row.line === line.value) : records.value)
const report = computed(() => annualReport(source.value, Number(year.value)))
const peak = computed(() => Math.max(1, ...report.value.months.map(month => month.calls + month.messages)))
const results = computed(() => searchHistory(source.value, query.value, kind.value, filterYear.value))
const zone = new Intl.DateTimeFormat().resolvedOptions().timeZone

function clear() {
  generation++
  busy.value = false
  records.value = []
  note.value = undefined
  transcriptError.value = false
  loaded.value = error.value = query.value = kind.value = filterYear.value = line.value = ''
  year.value = String(currentYear)
}
watch(() => JSON.stringify([sessionState.userID, sessionState.role, sessionState.allowedLineIDs]), clear, { flush: 'sync' })
watch([query, kind, filterYear, line], () => { limit.value = 20 })
onBeforeUnmount(clear)
async function load() {
  if (busy.value) return
  const run = ++generation
  progress.value = 0
  error.value = ''
  busy.value = true
  try {
    let rows = await readHistory(gateway, () => generation !== run, count => { progress.value = count })
    if (generation !== run) return
    transcriptError.value = false
    if (canReadNotes.value) {
      try {
        const data = await get(hubBase + '/status') as { inbox: TranscriptNote[] | null }
        if (generation !== run) return
        rows = withTranscripts(rows, data.inbox || [])
      } catch {
        if (generation !== run) return
        transcriptError.value = true
      }
    }
    records.value = rows
    if (!lines.value.some(option => option.value === line.value)) line.value = ''
    if (!years.value.some(option => option.value === year.value) || (!loaded.value && rows.length && !rows.some(row => new Date(row.date).getFullYear() === currentYear))) {
      year.value = String(rows[0] ? new Date(rows[0].date).getFullYear() : currentYear)
    }
    loaded.value = new Date().toISOString()
  } catch (cause) {
    if (generation !== run) return
    error.value = cause instanceof Error && cause.message === 'history-limit'
      ? copy.value.recordLimit
      : copy.value.readError
    records.value = []
    loaded.value = ''
  } finally { if (generation === run) busy.value = false }
}
function open(row: HistoryRow) {
  if (row.type === 'transcript') note.value = row
  else if (row.type === 'message' && row.thread) void router.push(messageThreadRoute(row.thread, { focus: row.id }))
  else if (row.type === 'call') void router.push({ name: 'calls', query: { selected: row.id } })
}
function excerpt(text: string) {
  const needle = query.value.trim()
  const index = needle ? text.toLocaleLowerCase().indexOf(needle.toLocaleLowerCase()) : -1
  const start = Math.max(0, index - 22)
  const end = Math.max(start + 110, index + needle.length + 22)
  return {
    before: (start ? '…' : '') + text.slice(start, index < 0 ? end : index),
    match: index < 0 ? '' : text.slice(index, index + needle.length),
    after: (index < 0 ? '' : text.slice(index + needle.length, end)) + (end < text.length ? '…' : '')
  }
}
const visible = computed(() => results.value.slice(0, limit.value).map(row => ({
  row, snippet: excerpt(row.content), time: new Date(row.date).toISOString()
})))
</script>

<template>
  <section class="insights">
    <header class="scan">
      <div>
        <h2>{{ copy.title }}</h2>
        <p v-if="busy" role="status">{{ copy.reading(progress.toLocaleString()) }}</p>
        <p v-else-if="loaded">{{ copy.updated(formatDateTime(loaded), records.length.toLocaleString(), zone) }}</p>
        <p v-else>{{ copy.intro }}</p>
      </div>
      <div class="actions">
        <button v-if="!busy" type="button" class="primary-button" @click="load">
          <RefreshCw v-if="loaded" :size="16" /><Search v-else :size="16" />
          {{ loaded ? copy.reload : copy.load }}
        </button>
        <button v-if="loaded || busy" type="button" class="secondary-button" @click="clear"><X :size="15" />{{ busy ? copy.stop : copy.clear }}</button>
      </div>
    </header>
    <p v-if="error" class="field-error" role="alert">{{ error }}</p>
    <p v-if="transcriptError" role="status">{{ copy.transcriptError }}</p>
    <p v-if="loaded && !records.length">{{ copy.empty }}</p>
    <template v-if="loaded && records.length">
      <div class="report">
        <header>
          <h3><ChartColumn :size="18" />{{ copy.report }}</h3>
          <div class="filters">
            <SelectControl v-if="lines.length > 1" v-model="line" :options="[{value:'',label:copy.allLines}, ...lines]" :label="copy.lineFilter" compact />
            <SelectControl v-model="year" :options="years" :label="copy.reportYear" compact />
          </div>
        </header>
        <dl>
          <div><dt>{{ copy.received }}</dt><dd>{{ report.received }}</dd></div>
          <div><dt>{{ copy.sent }}</dt><dd>{{ report.sent }}</dd></div>
          <div><dt>{{ copy.calls }}</dt><dd>{{ report.calls }}</dd></div>
          <div><dt>{{ copy.missed }}</dt><dd>{{ report.missed }}</dd></div>
          <div><dt>{{ copy.duration }}</dt><dd>{{ formatDuration(report.duration) }}</dd></div>
        </dl>
        <div class="legend"><span>{{ copy.messages }}</span><span>{{ copy.phone }}</span><small v-if="report.failed">{{ copy.failed(report.failed) }}</small></div>
        <div class="chart">
          <div v-for="(month, index) in report.months" :key="index" role="img"
            :aria-label="copy.month(index + 1, month.messages, month.calls)"
            :title="copy.month(index + 1, month.messages, month.calls)">
            <div class="bar">
              <i :style="{height: month.calls / peak * 100 + '%'}" />
              <i :style="{height: month.messages / peak * 100 + '%'}" />
            </div>
            <small>{{ index + 1 }}</small>
          </div>
        </div>
      </div>
      <div class="search">
        <h3><Search :size="18" />{{ copy.search }}</h3>
        <div class="fields">
          <input v-model="query" type="search" :placeholder="copy.query" :aria-label="copy.searchLabel" autocomplete="off" />
          <SelectControl v-model="kind" :options="types" :label="copy.type" />
          <SelectControl v-model="filterYear" :options="[{value:'',label:copy.allYears}, ...years]" :label="copy.yearFilter" />
        </div>
        <p role="status">{{ results.length ? copy.found(results.length.toLocaleString()) : copy.noResults }}</p>
        <button v-for="{ row, snippet, time } in visible" :key="row.type + row.line + row.id" type="button" class="result" @click="open(row)">
          <MessageSquare v-if="row.type === 'message'" :size="17" />
          <Phone v-else :size="17" :class="{ missed: row.missed }" />
          <span>
            <strong>{{ row.type === 'transcript' ? copy.transcript + ' · ' : '' }}{{ row.name || groupedPhone(row.peer) || copy.unknown }}</strong>
            <small>{{ formatDateTime(time) }} {{ homeTime(time, copy.beijing) }} · {{ lines.find(option => option.value === row.line)?.label }}</small>
            <span v-if="row.type !== 'call'">{{ snippet.before }}<mark v-if="snippet.match">{{ snippet.match }}</mark>{{ snippet.after }}</span>
            <span v-else>{{ row.missed ? copy.missed : row.incoming ? copy.incoming : copy.outgoing }} · {{ formatDuration(row.duration) }}</span>
          </span>
          <ChevronRight :size="16" />
        </button>
        <button v-if="results.length > limit" type="button" class="secondary-button" @click="limit += 20">{{ copy.more }}</button>
      </div>
    </template>
    <OverlayDialog v-if="note" open :label="copy.transcript" @close="note = undefined">
      <div class="transcript-note">
        <header>
          <strong>{{ copy.transcript }}</strong>
          <button type="button" class="icon-button" :aria-label="copy.close" @click="note = undefined"><X :size="18" /></button>
        </header>
        <p>{{ note.name || groupedPhone(note.peer) || copy.unknown }} · {{ formatDateTime(new Date(note.date).toISOString()) }}</p>
        <div>{{ note.content }}</div>
        <RouterLink v-if="note.call" :to="{ name: 'calls', query: { selected: note.call } }" class="secondary-button">{{ copy.calls }}</RouterLink>
        <small v-else>{{ copy.missingRecord }}</small>
      </div>
    </OverlayDialog>
  </section>
</template>

<style scoped>
.filters {display:flex;align-items:center;gap:8px;width:min(100%,310px);justify-content:flex-end}
.filters :deep(.select-control) {min-width:0;width:auto;flex:1}
.filters :deep(.select-control:last-child) {max-width:126px}
.transcript-note { display:grid; gap:12px; padding:20px; max-height:70dvh; overflow:auto; overflow-wrap:anywhere }
.transcript-note > div { white-space:pre-wrap; line-height:1.6 }
.insights .primary-button { background:var(--accent); color:var(--background); }
.insights {display:grid;grid-template-columns:minmax(0,1fr);gap:16px;min-width:0;color:var(--text);container-type:inline-size}
.scan,.report,.search {display:grid;grid-template-columns:minmax(0,1fr);gap:14px;padding:18px;background:var(--surface);border:1px solid var(--border);border-radius:14px;min-width:0}
.scan,header,.actions,h3,.legend {display:flex;gap:10px;align-items:center;flex-wrap:wrap}
header {justify-content:space-between}
header > div {min-width:0}
.scan > div:first-child {flex:1 1 250px}
h2,h3,p,dl,dd {margin:0}
h2 {font-size:1.08rem}
h3 {font-size:1rem}
h3 svg,.result > svg:first-child {color:var(--accent-strong)}
small,dt,p,.legend {color:var(--muted);font-size:.8rem;line-height:1.6}
p {margin-top:5px}
.field-error,.result .missed:first-child {color:var(--danger)}
dl {display:grid;grid-template-columns:repeat(5,minmax(0,1fr));gap:12px}
dd {font-size:clamp(1.05rem,3cqi,1.45rem);font-weight:650;font-variant-numeric:tabular-nums;overflow-wrap:anywhere}
.legend span:before {content:'';display:inline-block;width:8px;height:8px;border-radius:50%;margin-right:6px;background:var(--accent)}
.legend span:nth-child(2):before,.bar i:first-child {background:#3ac8ad}
.chart {display:grid;grid-template-columns:repeat(12,minmax(0,1fr));gap:4px;text-align:center}
.bar {height:102px;max-width:32px;margin:auto;display:flex;flex-direction:column;justify-content:flex-end;background:var(--surface-subtle);border-radius:6px;overflow:hidden}
.bar i {background:var(--accent)}
.fields {display:grid;grid-template-columns:minmax(0,1fr) 130px 130px;gap:8px}
.fields input {width:100%;min-width:0;border:1px solid var(--border-strong);border-radius:var(--radius-control);padding:10px 12px;background:var(--surface-subtle);color:var(--text)}
.result {display:flex;align-items:center;gap:12px;padding:12px 6px;border:0;border-top:1px solid var(--border);background:transparent;text-align:left;color:inherit}
.result:hover,.result:focus-visible {background:var(--surface-subtle)}
.result > span {display:grid;gap:5px;flex:1;min-width:0;overflow-wrap:anywhere}
.result > span span {font-size:.88rem;line-height:1.55}
mark {color:var(--accent-strong);background:var(--accent-soft)}
@container (max-width:600px) {
  .fields,dl {grid-template-columns:repeat(2,minmax(0,1fr))}
  .fields input {grid-column:1/-1}
  .report,.search,.scan {padding:13px}
  .result {gap:7px}
}
</style>
