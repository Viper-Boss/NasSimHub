<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { Play, RefreshCw, Trash2, Voicemail, X } from '@lucide/vue'
import { writeJSON } from '../api/client'
import { sessionState } from '../state/session'
import { bootstrapResource } from '../state/workspace'
import { lineDisplayLabel } from '../utils/lineIdentity'
import { requestConfirmation } from '../state/confirmation'
import { familyVoicemail } from '../i18n/familyVoicemail'
import SelectControl from './SelectControl.vue'
import AiTranslation from './AiTranslation.vue'

type Note = { id:string; line:string; created:number; expires:number }
type Box = { line:string; owner:string; enabled:boolean; days:number; revision:string }
type Person = { id:string; name:string; lines:string[] }
type Result = { notes:Note[]; people?:Person[]; boxes?:Box[]; ready?:boolean }
const {locale,t}=useI18n()
const copy=computed(()=>familyVoicemail(locale.value))
const emit=defineEmits<{close:[]}>()
const route=useRoute()
const state=ref<Result>({notes:[]})
const draft=ref<Box>()
const line=ref('')
const admin=computed(()=>sessionState.role==='admin')
const busy=ref(false)
const error=ref(false)
const saved=ref(false)
const current=ref('')
const source=ref('')
const ctl=new AbortController()
const lines=computed(()=> (bootstrapResource.data?.lines??[]).filter(l=>l.id && !l.module_only &&
  sessionState.allowedLineIDs.includes(l.id)).map(l=>({value:l.id,label:lineDisplayLabel(l)})))
const recipients=computed(()=>(state.value.people??[]).filter(p=>p.lines.includes(line.value)).map(p=>({value:p.id,label:p.name})))
const found=computed(()=>state.value.notes.find(n=>n.id===route.query.note))
const ordered=computed(()=>found.value?[found.value,...state.value.notes.filter(n=>n.id!==found.value?.id)]:state.value.notes)
const date=(ms:number)=>new Date(ms).toLocaleString(locale.value)
const label=(id:string)=>lines.value.find(l=>l.value===id)?.label || t('lines.deviceOfflineNoSwitch')
function reset(){
  const box=state.value.boxes?.find(b=>b.line===line.value)
  draft.value=box?{...box}:{line:line.value,owner:'',enabled:false,days:7,revision:''}
  if(!recipients.value.some(p=>p.value===draft.value?.owner))draft.value.owner=''
}
function stop(){
  if(source.value) URL.revokeObjectURL(source.value)
  source.value=''
  current.value=''
}
watch(line,()=>{reset();saved.value=false})
watch(()=>[sessionState.userID,sessionState.role,sessionState.allowedLineIDs.join('|')],()=>{
  stop();ctl.abort();state.value={notes:[]};emit('close')
},{flush:'sync'})
onBeforeUnmount(()=>{ctl.abort();stop()})
const send=(data:unknown)=>writeJSON('/api/v1/voicemail','POST',data,200,ctl.signal,30000)
async function run(job:()=>Promise<void>){
  if(busy.value||ctl.signal.aborted)return
  busy.value=true
  error.value=false
  saved.value=false
  try{await job()}catch{error.value=true}finally{busy.value=false}
}
async function refresh(){
  stop()
  state.value=await send({action:'list'}) as Result
  if(!line.value)line.value=lines.value[0]?.value??''
  reset()
}
async function listen(id:string){
  stop()
  const data=await send({action:'listen',id}) as {wav:string}
  if(ctl.signal.aborted)return
  const raw=atob(data.wav)
  const bytes=new Uint8Array(raw.length)
  for(let i=0;i<raw.length;i++)bytes[i]=raw.charCodeAt(i)
  source.value=URL.createObjectURL(new Blob([bytes],{type:'audio/wav'}))
  current.value=id
}
async function remove(id:string){
  if(!await requestConfirmation({title:copy.value.confirm,tone:'danger',confirmLabel:copy.value.remove}))return
  await run(async()=>{await send({action:'delete',id});await refresh()})
}
async function save(){
  await send({action:'save',mailbox:draft.value})
  await refresh()
  saved.value=true
}
onMounted(()=>run(refresh))
</script>
<template>
 <section class="mail">
  <header>
   <Voicemail :size="20"/><h2>{{copy.title}}</h2>
   <button class="icon-button" :disabled="busy" :aria-label="copy.refresh" @click="run(refresh)"><RefreshCw :size="17"/></button>
   <button class="icon-button" :aria-label="t('common.close')" @click="emit('close')"><X :size="19"/></button>
  </header>
  <p v-if="error" role="alert">{{copy.problem}}</p>
  <p v-if="route.query.note&&!found&&!busy">{{copy.unavailable}}</p>
  <p v-if="!busy&&!error&&!ordered.length">{{copy.empty}}</p>
  <article v-for="n in ordered" :key="n.id" :class="{focused:n.id===route.query.note}">
   <strong>{{label(n.line)}}</strong>
   <div class="row">
    <time>{{date(n.created)}}</time>
    <button class="secondary-button" :disabled="busy" @click="run(()=>listen(n.id))"><Play :size="14"/>{{copy.listen}}</button>
    <button class="icon-button" :disabled="busy" :aria-label="copy.remove" @click="remove(n.id)"><Trash2 :size="16"/></button>
   </div>
   <audio v-if="current===n.id" controls autoplay :src="source"></audio>
   <AiTranslation :line-id="n.line" :note="n.id" text="" kind="voicemail" />
   <small>{{copy.expires}} · {{date(n.expires)}}</small>
  </article>
  <p>{{copy.privacy}}</p>
  <details v-if="admin">
   <summary class="ui-disclosure-summary">{{copy.setup}}</summary>
   <p>{{state.ready?copy.ready:copy.setupHint}}</p>
   <RouterLink to="/center/voice">{{copy.configure}}</RouterLink>
   <p v-if="!lines.length">{{copy.noLine}}</p>
   <fieldset v-else-if="draft" :disabled="busy" @input="saved=false">
    <label>{{copy.line}}<SelectControl v-model="line" :options="lines" :label="copy.line" :placeholder="copy.choose"/></label>
    <label class="row"><input v-model="draft.enabled" class="ui-check" type="checkbox"/>{{copy.enable}}</label>
    <label>{{copy.owner}}<SelectControl v-model="draft.owner" :options="recipients" :label="copy.owner" :placeholder="copy.choose" @update:model-value="saved=false"/></label>
    <label>{{copy.days}}<input v-model.number="draft.days" type="number" min="1" max="30" step="1"/></label>
    <small>{{copy.hint}}</small><small>{{copy.capacity}}</small>
    <button class="primary-button" :disabled="!draft.owner||!Number.isInteger(draft.days)||draft.days<1||draft.days>30||busy" @click="run(save)">{{saved?copy.saved:copy.save}}</button>
   </fieldset>
  </details>
 </section>
</template>
<style scoped>
.mail{max-height:78dvh;overflow:auto;overscroll-behavior:contain;padding:18px;overflow-wrap:anywhere}
header,.row{display:flex;align-items:center;gap:10px}
.row{flex-wrap:wrap}
h2,time{flex:1;margin:0}
h2{font-size:18px}
article,details{padding:14px 0;border-top:1px solid var(--border);margin-top:14px}
article,fieldset,label{display:grid;gap:10px;min-width:0}
fieldset{border:0;padding:0;margin:16px 0 0}
summary,a,.focused strong{color:var(--accent-strong);cursor:pointer}
small,p,time{font-size:13px;color:var(--muted-strong);line-height:1.55}
[role=alert]{color:var(--danger)}
input[type=number],audio{width:100%;max-width:100%}
input[type=number]{color:var(--text);background:var(--surface-subtle);border:1px solid var(--border);padding:10px;border-radius:10px}
</style>
