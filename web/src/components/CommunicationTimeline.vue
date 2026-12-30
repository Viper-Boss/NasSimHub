<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted, nextTick, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RefreshCw } from '@lucide/vue'
import { get, fixtureMode } from '../api/client'
import { history } from '../api/forwarding'
import { hubBase } from '../api/hubExtras'
import type { HubEvent } from '../api/hubOps'
import { activityLabels } from '../i18n/activity'
import { historyWord } from '../i18n/upgradeHistory'
import { bootstrapResource, lineLabel } from '../state/workspace'

const props=defineProps<{events:HubEvent[]; readAt:number; notice?: number}>()
const tabs=['all','ops','calls','sms','updates','delivery'] as const
type Kind=typeof tabs[number]
type Row={ at:number; kind:Kind; action:string; line?:string; level?:string; info?:string }
type Upgrade={finished?:number; started?:number; status:string; to?:string}
const {locale}=useI18n()
const t=computed(()=>activityLabels(locale.value))
const filter=ref<Kind>('all')
const limit=ref(15)
const data=ref<Row[]>([])
const busy=ref(false)
const partial=ref(false)
const rows=computed(()=>[
  ...props.events.map(e=>({at:e.at,kind:'ops' as const,action:e.text,level:e.level} as Row)), ...data.value
].filter(r=>r.at>0 && (filter.value==='all'||filter.value===r.kind)).sort((a,b)=>b.at-a.at))
const timeline = ref<HTMLElement>()
const found = computed(() => !!props.notice && props.events.some(e => e.at === props.notice))
watch([() => props.notice, found], async ([at]) => {
  if (!at) return
  // A call and a journal entry can share the same millisecond.
  filter.value = 'ops'
  limit.value = Math.max(15, rows.value.findIndex(r => r.at === at) + 1)
  await nextTick()
  if (props.notice !== at) return
  const target = timeline.value?.querySelector<HTMLElement>('[aria-current="true"], .notice-missing')
  target?.focus({ preventScroll: true })
  target?.scrollIntoView?.({ block: 'center' })
}, { immediate: true })
function text(row:Row){
  if(row.kind==='ops')return row.action
  if(row.kind==='updates')return [row.info,historyWord(locale.value,row.action)||t.value.unknown].filter(Boolean).join(' · ')
  const line=bootstrapResource.data?.lines.find(l=>l.id===row.line)
  const name=Object.hasOwn(t.value,row.action)? t.value[row.action as keyof typeof t.value] : t.value.unknown
  return [name,line ? lineLabel(line) : row.line ? t.value.line : ''].filter(Boolean).join(' · ')
}
let timer:number|undefined
async function load(){
  if(fixtureMode || busy.value || document.hidden)return
  busy.value=true
  const next:Row[]=[]
  let incomplete=false
  const results=await Promise.allSettled([
    get(hubBase+'/activity').then(value=>{
      const result=value as {items:Row[];partial:boolean}
      incomplete=!!result.partial
      next.push(...result.items)
    }),
    history().then(value=>{for(const row of value.rows) next.push({at:row.created*1000,kind:'delivery',action:row.state})}),
    get(hubBase+'/upgrade-history').then(value=>{
      for(const u of (value as {items:Upgrade[]}).items) next.push({at:u.finished||u.started||0,kind:'updates',action:u.status,info:u.to})
    })
  ])
  partial.value=incomplete||results.some(r=>r.status==='rejected')
  data.value=next
  busy.value=false
}
const emit = defineEmits<{ refresh: [] }>()
function refresh(){
  if (document.hidden || fixtureMode) return
  emit('refresh')
  void load()
}
onMounted(()=>{
  void load()
  timer=window.setInterval(load,60000)
  document.addEventListener('visibilitychange',refresh)
})
onUnmounted(()=>{
  window.clearInterval(timer)
  document.removeEventListener('visibilitychange',refresh)
})
</script>
<template>
  <div ref="timeline" class="timeline">
    <div class="types">
      <button v-for="kind in tabs" :key="kind" type="button" :aria-pressed="filter===kind" @click="filter=kind;limit=15">{{t[kind]}}</button>
      <button type="button" :aria-label="t.refresh" :disabled="busy || fixtureMode" @click="refresh"><RefreshCw :size="15"/></button>
    </div>
    <p v-if="partial" role="status">{{t.partial}}</p>
    <p v-if="notice && !found" class="notice-missing" role="status" tabindex="-1">{{historyWord(locale,'none')}}</p>
    <ol :aria-busy="busy">
      <li v-for="(row,index) in rows.slice(0,limit)" :key="index"
        :aria-current="row.kind==='ops' && row.at===notice ? 'true' : undefined" :tabindex="row.kind==='ops' && row.at===notice ? -1 : undefined"
        :class="{fresh:row.kind==='ops'&&row.at>readAt, danger:row.level==='warning'||['failed','missed','rollback_failed'].includes(row.action)}">
        <b>{{t[row.kind]}}</b><span>{{text(row)}}</span>
        <time>{{new Date(row.at).toLocaleString(locale,{month:'short',day:'numeric',hour:'2-digit',minute:'2-digit',second:'2-digit'})}}</time>
      </li>
    </ol>
    <p v-if="!busy && !rows.length">{{t.empty}}</p>
    <button v-if="rows.length>limit" type="button" class="text-button" @click="limit+=25">{{t.more}}</button>
    <small>{{t.note}}</small>
  </div>
</template>
<style scoped>
.timeline li[aria-current="true"] { background:var(--accent-soft); outline:2px solid var(--accent); outline-offset:-2px; border-radius:10px; }
.types{display:flex;flex-wrap:wrap;gap:6px}
.types button{background:var(--surface-subtle);color:var(--muted);border-radius:9px;padding:7px 10px;font-size:13px}
.types button[aria-pressed=true]{color:var(--accent);background:color-mix(in srgb,var(--accent) 12%,transparent)}
.types button:last-child{margin-inline-start:auto}
ol{max-height:370px;overflow:auto;padding:0;margin:10px 0}
li{display:flex;align-items:center;flex-wrap:wrap;gap:5px 12px;padding:10px 4px;border-bottom:1px solid var(--border);font-size:13px}
li span{flex:1 1 150px;overflow-wrap:anywhere}
b{color:var(--accent);font-size:12px}
.danger b{color:var(--warning)}
.fresh span{font-weight:700}
time,small{color:var(--muted);font-size:12px}
</style>
