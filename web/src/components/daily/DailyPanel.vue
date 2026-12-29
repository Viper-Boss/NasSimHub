<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { AudioLines, Bell, CheckCheck, ChevronRight, Cpu, History, Mail, MessageCircle, Phone, PhoneMissed, Search, UsersRound, WifiOff, X } from '@lucide/vue'
import { fixtureMode } from '../../api/client'
import { bootstrapResource, callsResource, capabilityReason, contactsResource, ensureSearchData, lineForKey, lineLabel, threadsResource } from '../../state/workspace'
import { messageComposeRoute, messageThreadRoute } from '../../router/messageRoute'
import { useStamp } from '../followups/presentation'
import OverlayDialog from '../OverlayDialog.vue'
import { account, chatJump, daily, filterNotices, type Kind, type DailyRow } from './api'
import { dailyCopy, statuses } from './copy'
import { sessionState } from '../../state/session'
import { panel } from './launch'

const { locale,t } = useI18n()
const zh = computed(() => locale.value.startsWith('zh'))
const router = useRouter()
const stamp = useStamp()
const kind = ref('')
const unread = ref(false)
const query = ref('')
const input = ref<HTMLInputElement>()
const history = ref<DailyRow[]>([])
const failed = ref(false)
const pending = ref(false)
const search = computed(() => panel.value === 'search')
const icons = { contact:UsersRound, sms:Mail, call:Phone, recording:AudioLines, chat:MessageCircle, device:Cpu, offline:WifiOff, system:Bell, upgrade:History, missed:PhoneMissed, voicemail:AudioLines, report:History }
const copy = computed(() => dailyCopy(zh.value))
const labels = computed(() => copy.value.labels)
const noticeKinds: Kind[] = ['sms','missed','voicemail','report','chat','offline','upgrade','system']
const term = computed(() => query.value.trim().toLocaleLowerCase())
const admin = computed(() => sessionState.role === 'admin')
function hits(...values: (string|undefined)[]) {
  const digits = term.value.replace(/\D/g,'')
  return values.some(v => v && (v.toLocaleLowerCase().includes(term.value) ||
    (digits && v.replace(/\D/g,'').includes(digits))))
}
const rows = computed(() => {
  if (!search.value) return filterNotices(history.value,kind.value,unread.value)
  if (!term.value) return []
  const matches: DailyRow[] = history.value.slice()
  // Supplement history with live device aliases and formatted phone matches.
  for (const l of bootstrapResource.data?.lines ?? []) {
    if (l.id && (admin.value || sessionState.allowedLineIDs.includes(l.id)) && !l.module_only && hits(l.model,l.operator,l.device_name,lineLabel(l),l.phone_number))
      matches.push({kind:'device',id:l.id,title:lineLabel(l)})
  }
  if (fixtureMode) {
    for (const c of contactsResource.data.filter(c => hits(c.display_name,...c.phones.map(p=>p.number))).slice(0,5))
      if (!matches.some(m=>m.kind==='contact' && m.id===c.id)) matches.push({kind:'contact',id:c.id,title:c.display_name,detail:c.phones[0]?.number})
    for (const c of callsResource.data.filter(c=>hits(c.remote_number,c.display_name)).slice(0,5))
      if (!matches.some(m=>m.kind==='call' && m.id===c.id)) matches.push({kind:'call',id:c.id,title:c.remote_number,line:c.line_id,detail:c.display_name})
    for (const c of threadsResource.data.filter(c=>hits(c.peer,c.last_content,c.contact_name)).slice(0,5))
      if (!matches.some(m=>m.kind==='sms' && m.title===c.peer && m.line===c.line_id)) matches.push({kind:'sms',id:'',title:c.peer,line:c.line_id,detail:c.last_content})
  }
  return matches
})
let controller: AbortController | undefined
let timer: ReturnType<typeof setTimeout> | undefined
function cancel() {clearTimeout(timer);controller?.abort();controller=undefined;pending.value=false}
async function refresh(read?:string[]) {
  cancel()
  const request = new AbortController()
  controller=request
  pending.value=true
  failed.value=false
  try {
    const result=await daily(search.value?'search':'notices',request.signal,search.value?term.value:'',read)
    if (!request.signal.aborted) history.value=result
  } catch {
    if (!request.signal.aborted) failed.value=true
  } finally {
    if (!request.signal.aborted) pending.value=false
  }
}
watch(panel, () => {
  query.value='';kind.value='';unread.value=false
  if(search.value)void nextTick(()=>input.value?.focus())
}, {flush:'sync'})
watch([account,term,panel], () => {
  cancel()
  history.value=[]
  failed.value=false
  if (!panel.value) return
  if (!search.value) {void refresh();return}
  if (fixtureMode) void ensureSearchData()
  if(!term.value)return
  pending.value=true
  timer=setTimeout(()=>void refresh(),240)
}, {immediate:true})
watch(account,()=>{panel.value=''},{flush:'sync'})
onBeforeUnmount(cancel)
const markable=computed(()=>rows.value.flatMap(r=>r.token&&!r.read?[r.token]:[]))
const close=()=>{panel.value=''}
function subtitle(row:DailyRow){
  const l=row.line && lineForKey(row.line)
  const detail=row.detail || ''
  return [l && lineLabel(l),zh.value && (row.kind==='upgrade'||row.kind==='system') ? statuses[detail]||detail : detail].filter(Boolean).join(' · ')
}
async function visit(row:DailyRow) {
  const old=account.value
  if(row.token&&!row.read){
    await refresh([row.token])
    if(old!==account.value || !controller || search.value || failed.value)return
  }
  const q=query.value.trim()
  close()
  if(row.kind==='sms')return router.push(messageThreadRoute(row.line+'|'+row.title,row.id?{focus:row.id}:{}))
  if(row.kind==='contact')return router.push({name:'contacts',params:{contactId:row.id}})
  if(row.kind==='call'||row.kind==='missed')return router.push({name:'calls',query:{selected:row.id}})
  if(row.kind==='voicemail')return router.push({name:'calls',query:{voicemail:'1',note:row.id}})
  if(row.kind==='report')return router.push('/assistant')
  if(row.kind==='device')return router.push({path:'/devices',query:{device:row.id}})
  if(row.kind==='recording')return router.push({name:'recordings',query:{selected:row.id,call:row.title}})
  if(row.kind==='chat' && row.title){
    const target={scope:old,peer:row.token?'':row.title,id:row.id,at:row.at||0,term:q}
    chatJump.value=target
    setTimeout(()=>{if(chatJump.value===target)chatJump.value=null},30_000)
    return router.push({name:'nmobile'})
  }
  return router.push({path:row.kind==='upgrade'?'/center/upgrades':'/center/operations',query:{notice:row.kind==='upgrade'?row.id:String(row.at)}})
}
</script>

<template>
  <OverlayDialog :open="true" :label="search?t('shell.globalSearch'):(copy.title)" :initial-focus="search?'#daily-term':undefined" @close="close">
    <div class="daily">
      <header>
        <button type="button" :aria-pressed="search" @click="panel='search'"><Search :size="16"/>{{ t('shell.globalSearch') }}</button>
        <button type="button" :aria-pressed="!search" @click="panel='notices'"><Bell :size="16"/>{{ copy.title }}</button>
        <button type="button" class="end" :aria-label="t('common.close')" @click="close"><X :size="18"/></button>
      </header>
      <input v-if="search" id="daily-term" ref="input" v-model="query" type="search" maxlength="100" autocomplete="off" :aria-label="t('shell.globalSearch')" :placeholder="copy.placeholder">
      <div v-else class="tools">
        <button type="button" @click="close();router.push('/assistant')">{{copy.assistant}}</button>
        <div class="categories" role="group" :aria-label="copy.type">
          <button type="button" :aria-pressed="kind===''" @click="kind=''">{{ copy.all }}</button>
          <button v-for="k in noticeKinds.filter(k=>admin||k==='missed'||k==='sms'||k==='voicemail'||k==='report')" :key="k" type="button" :aria-pressed="kind===k" @click="kind=k">{{ labels[k] }}</button>
        </div>
        <button type="button" :aria-pressed="unread" @click="unread=!unread">{{ copy.unread }}</button>
        <button type="button" :disabled="!markable.length||pending" @click="refresh(markable)"><CheckCheck :size="15"/>{{ copy.mark }}</button>
      </div>
      <div class="scroll">
        <template v-if="search&&!term">
          <p>{{ copy.hint }}</p>
          <p v-if="admin">{{ copy.extra }}</p>
          <button v-if="!capabilityReason('message')" type="button" @click="close();router.push(messageComposeRoute({recipient:'',name:'',lineKey:''}))">{{ t('dashboard.newMessage') }}</button>
        </template>
        <p v-if="failed" role="alert">{{ copy.error }} <button @click="refresh()">{{ copy.retry }}</button></p>
        <p v-else-if="pending" role="status">{{ copy.loading }}</p>
        <p v-else-if="!rows.length&&(!search||term)">{{ search?t('shell.noSearchResults'):(copy.empty) }}</p>
        <button v-for="(row,i) in rows" :key="row.token||i" type="button" class="item" :disabled="!search&&pending" @click="visit(row)">
          <span class="glyph" :class="{dot:row.token&&!row.read}"><component :is="icons[row.kind]" :size="18"/></span>
          <span class="text">
            <span class="meta">{{ labels[row.kind] }}<time v-if="row.at">{{ stamp(row.at) }}</time></span>
            <strong v-if="row.kind!=='chat'&&row.kind!=='recording'">{{ row.title||labels[row.kind] }}</strong>
            <small v-if="subtitle(row)">{{ subtitle(row) }}</small>
          </span>
          <ChevronRight :size="15"/>
        </button>
      </div>
      <small v-if="!search">{{ copy.readHint }}</small>
    </div>
  </OverlayDialog>
</template>
<style scoped>
.daily{display:flex;flex-direction:column;gap:12px;max-height:min(78dvh,720px);padding:16px;min-width:0}
header,.tools,.meta,button,.glyph{display:flex;align-items:center;gap:7px}
.tools{flex-wrap:wrap}
button{border:1px solid transparent;border-radius:10px;background:transparent;color:var(--muted-strong);padding:8px 10px;min-height:38px;cursor:pointer;font-size:13px}
button:hover:not(:disabled),button[aria-pressed=true]{background:var(--accent-soft);color:var(--accent-strong)}
.categories{display:flex;overflow-x:auto;flex:1 0 100%;min-width:0;white-space:nowrap;gap:4px}
button:disabled{opacity:.6;cursor:default}
.end,time{margin-inline-start:auto}
input{border:1px solid var(--border);background:var(--surface-subtle);padding:12px;border-radius:12px;min-width:0;width:100%;font-size:16px;color:var(--text)}
.scroll{overflow-y:auto;overscroll-behavior:contain;min-height:0}
.item{width:100%;padding:12px 7px;text-align:start;gap:12px;border-radius:12px}
.item+.item{border-top:1px solid var(--border)}
.glyph{position:relative;flex:none;background:var(--accent-soft);color:var(--accent-strong);justify-content:center;border-radius:12px;width:38px;height:38px}
.dot:after{content:'';position:absolute;right:-1px;top:-1px;width:9px;height:9px;border-radius:50%;background:#ef4444;border:2px solid var(--surface)}
.text{display:grid;flex:1;gap:4px;min-width:0}
strong,small{overflow-wrap:anywhere;white-space:normal;line-height:1.5}
strong{font-size:14px;color:var(--text)}
small,p,.meta{font-size:12px;color:var(--muted-strong)}
.meta{color:var(--accent-strong)}
time{color:var(--muted)}
@media(max-width:560px){.daily{padding:12px;gap:9px}.tools{gap:4px}button{padding:7px;min-height:40px}}
</style>
