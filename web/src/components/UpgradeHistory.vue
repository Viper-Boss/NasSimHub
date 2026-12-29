<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch, nextTick } from 'vue'
import { useI18n } from 'vue-i18n'
import { History, RefreshCw, Server, Usb, ArrowRight } from '@lucide/vue'
import { get, fixtureMode } from '../api/client'
import { hubBase } from '../api/hubExtras'
import { hubVersion, stickVersion } from '../firmwareVersion'
import { historyWord } from '../i18n/upgradeHistory'

type Entry = {
  id: string; source: string; device?: string; from?: string; to?: string
  status: string; reason?: string; started?: number; finished?: number
}
const props = defineProps<{ revision?: number; notice?: string }>()
const { locale } = useI18n()
const word = (key: string) => historyWord(locale.value, key)
const rows = ref<Entry[]>([])
const filter = ref('all')
const limit = ref(6)
const loading = ref(false)
const failed = ref(false)
const persistent = ref(true)
const panel = ref<HTMLElement>()
const loaded = ref(false)
const found = computed(() => !!props.notice && rows.value.some(row => row.id === props.notice))
const issue = (row: Entry) => ['unknown','failed','rollback','rollback_failed'].includes(row.status)
const matches = computed(() => rows.value.filter(row => {
  if (filter.value === 'issues') return issue(row)
  if (filter.value === 'NAS') return !row.device
  return filter.value === 'all' || !!row.device
}))
const date = computed(() => new Intl.DateTimeFormat(locale.value, {dateStyle:'medium',timeStyle:'medium'}))
function version(row: Entry, raw?: string) {
  if (!raw) return word('unknownVersion')
  return row.device ? stickVersion(Number(raw)) : hubVersion(raw)
}
function duration(row: Entry) {
  if (!row.started || !row.finished || row.finished < row.started) return ''
  const seconds = Math.round((row.finished - row.started) / 1000)
  if (!seconds) return word('subsecond')
  const mins = Math.floor(seconds / 60)
  const secs = seconds % 60
  return [mins ? mins + word('minutes') : '', secs ? secs + word('seconds') : ''].filter(Boolean).join(' ')
}
function note(row: Entry) {
  if (row.status === 'running') return word('observed')
  return row.reason ? word(row.reason === 'pending' ? 'conflict' : row.reason) : ''
}
let timer = 0
let closed = false
async function refresh() {
  if (loading.value || closed || fixtureMode) return
  clearTimeout(timer)
  loading.value = true
  try {
    const data = await get(hubBase+'/upgrade-history') as {items: Entry[];persistent:boolean}
    if (!Array.isArray(data?.items)) throw new Error()
    rows.value = data.items
    persistent.value = data.persistent
    failed.value = false
  } catch {
    failed.value = true
  } finally {
    loading.value = false
    loaded.value = true
    if (!closed && !document.hidden) timer = window.setTimeout(refresh, rows.value.some(r=>!r.finished) ? 10000 : 60000)
  }
}
function visibility() {
  if (document.hidden) clearTimeout(timer)
  else void refresh()
}
watch(filter, () => {limit.value = 6}, { flush: 'sync' })
watch(() => props.notice, id => { if (id && !found.value) void refresh() })
// React to a new target or a late response, without stealing focus on every poll.
watch([() => props.notice, loaded, found], async ([id, ready]) => {
  if (!id || !ready) return
  filter.value = 'all'
  limit.value = Math.max(6, rows.value.findIndex(row => row.id === id) + 1)
  await nextTick()
  if (props.notice !== id) return
  const target = panel.value?.querySelector<HTMLElement>('[aria-current="true"], .notice-missing')
  target?.focus({ preventScroll: true })
  target?.scrollIntoView?.({ block: 'center' })
})
watch(() => props.revision, refresh)
onMounted(() => {document.addEventListener('visibilitychange', visibility); void refresh()})
onUnmounted(() => {closed = true; clearTimeout(timer); document.removeEventListener('visibilitychange', visibility)})
</script>
<template>
  <section ref="panel" class="hub-card upgrade-history" aria-labelledby="history-title">
    <div class="hub-row hub-between">
      <h3 id="history-title" class="hub-row"><History :size="18"/>{{word('title')}}</h3>
      <button class="hub-btn" :disabled="loading || fixtureMode" @click="refresh"><RefreshCw :size="14"/>{{word('refresh')}}</button>
    </div>
    <p v-if="failed" role="alert" class="hub-warn notice-missing" tabindex="-1">{{word('readError')}}</p>
    <p v-else-if="notice && loaded && !found" role="status" class="notice-missing" tabindex="-1">{{word('none')}}</p>
    <p v-if="!persistent" role="alert" class="hub-warn">{{word('storage')}}</p>
    <template v-if="rows.length">
      <div class="hub-row filters">
        <button v-for="key in ['all','NAS','sticks','issues']" :key="key" class="hub-btn" :aria-pressed="filter===key" @click="filter=key">
          {{key==='NAS' ? key : word(key)}}
        </button>
      </div>
      <p v-if="!matches.length">{{word('none')}}</p>
      <article v-for="row in matches.slice(0,limit)" :key="row.id" class="hub-rule entry"
        :aria-current="row.id===notice ? 'true' : undefined" :tabindex="row.id===notice ? -1 : undefined">
        <div>
          <strong class="hub-row"><component :is="row.device ? Usb : Server" :size="16"/>{{row.device ? word('sticks')+' · …'+row.device : word(row.source)}}</strong>
          <small v-if="row.started || row.finished">{{date.format(row.started || row.finished)}}</small>
        </div>
        <div>
          <div class="hub-row versions"><template v-if="row.from">{{version(row,row.from)}}<ArrowRight :size="14"/></template><b>{{version(row,row.to)}}</b></div>
          <small v-if="row.device">{{word(row.source)}}</small>
        </div>
        <div class="result">
          <strong :class="issue(row) ? 'hub-warn' : ['success','confirmed'].includes(row.status) ? 'hub-good' : 'waiting'">{{word(row.status) || word('unknown')}}</strong>
          <small v-if="duration(row)">{{word('elapsed')}} {{duration(row)}}</small>
        </div>
        <p v-if="note(row)" class="reason">{{note(row)}}</p>
      </article>
      <button v-if="matches.length>limit" class="hub-btn" @click="limit+=10">{{word('more')}} · {{matches.length-limit}}</button>
    </template>
    <p v-else-if="!failed">{{word(loading?'loading':'empty')}}</p>
  </section>
</template>
<style scoped>
.upgrade-history{container-type:inline-size}
.entry[aria-current="true"]{background:var(--accent-soft);outline:2px solid var(--accent);outline-offset:-2px;border-radius:10px}
.filters{gap:5px}
.filters button{min-height:32px;padding:5px 10px;border-color:transparent;color:var(--muted)}
.filters [aria-pressed=true]{background:var(--accent-soft);color:var(--accent);border-color:var(--border)}
.entry{display:grid;grid-template-columns:1.1fr 1fr auto;align-items:start;gap:6px 14px;font-variant-numeric:tabular-nums}
.entry>div{display:grid;gap:3px;min-width:0}
.versions{gap:5px}
.waiting,.entry :deep(svg){color:var(--accent)}
.result{text-align:end}
.reason{grid-column:1/-1}
@container(max-width:560px){
  .entry{grid-template-columns:1fr auto;gap:6px}
  .entry>div:nth-child(2){grid-row:2;grid-column:1/-1;display:flex;flex-wrap:wrap;align-items:center;gap:8px}
}
</style>
