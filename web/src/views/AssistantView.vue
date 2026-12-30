<script setup lang="ts">
import {assistantWord,type AssistantKey} from '../i18n/assistant'
import {computed,ref,watch,onBeforeUnmount} from 'vue'
import {useI18n} from 'vue-i18n'
import {ShieldCheck,Languages,CalendarClock,AudioLines,RefreshCw,Trash2,ArrowUpRight,Server} from '@lucide/vue'
import {assistant,type AssistantState,type Report} from '../api/assistant'
import {sessionState} from '../state/session'
import {bootstrapResource,lineName} from '../state/workspace'
import {requestConfirmation} from '../state/confirmation'
import {account} from '../components/daily/api'
import {revokeSmsAnalysis} from './messages/smsAssistant'
const {locale}=useI18n()
const say=(key:AssistantKey)=>assistantWord(locale.value,key)
const state=ref<AssistantState>()
const draft=ref<AssistantState['preferences']>()
const service=ref<AssistantState['service']>()
const report=ref<Report|null>()
const secret=ref(''),forget=ref(false),busy=ref(false),notice=ref(''),failed=ref(false)
const admin=computed(()=>sessionState.role==='admin')
const lines=computed(()=>(bootstrapResource.data?.lines||[]).filter(l=>!l.module_only&&sessionState.allowedLineIDs.includes(l.id)))
const serviceDirty=computed(()=>!!secret.value||forget.value||JSON.stringify(service.value)!==JSON.stringify(state.value?.service))
const totals=computed(()=>[
 [say('important_sms'),report.value?.lines.reduce((a,b)=>a+b.important,0)],
 [say('missed_calls'),report.value?.lines.reduce((a,b)=>a+b.missed,0)],
 [say('voice_notes'),report.value?.lines.reduce((a,b)=>a+b.notes,0)],
 [say('device_alerts'),report.value?.alerts]
].filter(t=>t[1]!==undefined))
let ctl:AbortController|undefined
const date=(t:number)=>new Date(t).toLocaleString(locale.value)
async function run(action:string){
 if(busy.value)return
 const c=new AbortController()
 ctl=c;busy.value=true;notice.value='';failed.value=false
 try{
  const s=state.value
  if(action==='report'){
   const next=await assistant<Report>('report',{},c.signal)
   if(!c.signal.aborted)report.value=next
   return
  }
  if(s&&action!=='read'){
   const external=action==='save'&&draft.value?.external
   if(action==='delete'||external){
    const ok=await requestConfirmation({title:action==='delete'?say('revoke_and_clear_assistant_data'):say('allow_external_translation'),
     message:action==='delete'?say('deletes_your_grants_transcripts_and_report_ke'):s.service.base+' · '+say('only_selected_filtered_text_will_be_sent_prov'),
     tone:action==='delete'?'danger':'default'})
    if(!ok||c.signal.aborted)return
   }
   const fields={version:s.version,provider_version:s.provider_version,...(action==='provider'?{service:{...service.value,key:secret.value},forget:forget.value}:action==='save'?{preferences:draft.value,confirm:!!external}:{})}
   await assistant(action,fields,c.signal)
   if(c.signal.aborted)return
   if(action==='delete')revokeSmsAnalysis([])
   if(action==='save')revokeSmsAnalysis(draft.value?.lines??[])
   notice.value=action==='test'?say('model_responded'):say('updated')
   if(action==='test')return
  }
  const saved=await assistant<AssistantState>('read',{},c.signal)
  if(c.signal.aborted)return
  state.value=saved
  if(action!=='provider'||!draft.value)draft.value={...saved.preferences,lines:[...(saved.preferences.lines||[])]}
  else draft.value.external=false
  if(action!=='save'||!service.value){
    service.value={...saved.service};secret.value='';forget.value=false
  }
  report.value=saved.last
 }catch(e){
  if(!c.signal.aborted){
    const code=(e as {status?:number}).status
    failed.value=true
    notice.value=code===409?say('settings_changed_refresh_and_review'):code===400?say('check_time_zone_schedule_and_url'):code===429?say('please_wait_before_retrying'):say('check_permissions_https_and_local_services')
  }
 }finally{if(ctl===c)busy.value=false}
}
watch(account,()=>{
 ctl?.abort();state.value=draft.value=service.value=report.value=undefined;secret.value='';forget.value=busy.value=false
 if(account.value)void run('read')
},{immediate:true,flush:'sync'})
onBeforeUnmount(()=>{ctl?.abort();secret.value=''})
</script>

<template>
 <div class="assistant-page">
  <main>
   <header><div><h1>{{say('ai_assistant')}}</h1>
    <p>{{say('enable_each_sim_separately_standard_calls_and')}}</p></div>
    <button class="secondary-button" :disabled="busy" @click="run('read')"><RefreshCw :size="16"/>{{say('refresh')}}</button></header>
   <p v-if="notice||busy" class="feedback" :class="{warn:failed}" role="status">{{busy?say('working'):notice}}</p>
   <div v-if="state&&draft&&service" class="stack">
    <section class="overview">
     <header><h2><CalendarClock/>{{say('daily_report')}}</h2>
     <button class="secondary-button" :disabled="busy||!state.preferences.lines?.length" @click="run('report')">{{say('last_24_hours')}}</button></header>
     <template v-if="report">
      <p>{{date(report.from)}} – {{date(report.to)}}</p>
      <div class="stats"><div v-for="item in totals" :key="String(item[0])"><span>{{item[0]}}</span><strong>{{item[1]}}</strong></div></div>
      <div v-for="r in report.lines" :key="r.line" class="line"><b>{{lineName(r.line)}}</b>
       <small>{{say('sms')}} {{r.important}} · {{say('missed')}} {{r.missed}} · {{say('voicemail')}} {{r.notes}}</small></div>
     </template>
     <p v-else>{{say('authorize_a_sim_for_a_24_hour_overview_or_sch')}}</p>
    </section>
    <section>
     <h2><ShieldCheck/>{{say('my_lines_and_privacy')}}</h2>
     <p>{{say('audio_stays_local_only_the_latest_report_is_s')}}</p>
     <label v-for="l in lines" :key="l.id" class="line"><b>{{lineName(l.id)}}</b><input class="ui-switch" type="checkbox" v-model="draft.lines" :value="l.id" :disabled="busy"/></label>
     <p v-if="!lines.length">{{say('no_available_sims')}}</p>
     <div class="line"><span><AudioLines :size="16"/> {{say('local_transcription')}}</span>{{state.asr?say('configured'):say('not_configured')}}</div>
     <div class="line"><span><Languages :size="16"/> {{say('text_translation')}}</span>{{state.service.base||say('not_configured')}}</div>
     <label v-if="state.provider_version&&!state.local" class="line">{{say('allow_filtered_text_with_confirmation_per_req')}}<input class="ui-switch" type="checkbox" v-model="draft.external" :disabled="busy"/></label>
     <p>{{say('codes_and_sensitive_text_are_blocked_translat')}} {{state.used}} / {{state.service.limit}}</p>
     <label class="line">{{say('schedule_a_report_in_notifications')}}<input class="ui-switch" type="checkbox" v-model="draft.report" :disabled="busy"/></label>
     <div v-if="draft.report" class="grid">
      <label>{{say('report_time')}}<input v-model="draft.at" type="time"/></label>
      <label>{{say('time_zone')}}<input v-model.trim="draft.zone" placeholder="Asia/Shanghai"/></label>
      <label>{{say('quiet_from')}}<input v-model="draft.quiet_start" type="time"/></label>
      <label>{{say('quiet_until')}}<input v-model="draft.quiet_end" type="time"/></label>
     </div>
     <p v-if="draft.report">{{say('reports_wait_until_quiet_hours_end_equal_time')}}</p>
     <footer><button class="primary-button" :disabled="busy||draft.report&&!draft.lines.length" @click="run('save')">{{say('save_consent_and_report')}}</button>
      <button class="secondary-button danger" :disabled="busy" @click="run('delete')"><Trash2 :size="15"/>{{say('revoke_and_clear')}}</button></footer>
    </section>
    <section v-if="admin">
     <h2><Server/>{{say('translation_service')}}</h2>
     <p>{{say('use_an_openai_compatible_base_url_prefer_loop')}}</p>
     <div class="grid">
      <label>{{say('base_url')}}<input v-model.trim="service.base" type="url" placeholder="http://127.0.0.1:11434/v1"/></label>
      <label>{{say('model')}}<input v-model.trim="service.model" placeholder="local-model"/></label>
      <label>{{say('api_key')}}<input v-model.trim="secret" :disabled="forget" type="password" autocomplete="new-password" :placeholder="state.key_set?say('encrypted'):say('optional_locally')"/></label>
      <label>{{say('daily_translations_per_user')}}<input type="number" v-model.number="service.limit" min="1" max="500"/></label>
     </div>
     <label v-if="state.key_set" class="line">{{say('remove_key_on_save')}}<input v-model="forget" type="checkbox" class="ui-check"/></label>
     <footer><button class="primary-button" :disabled="busy||!service.base||!service.model||!serviceDirty" @click="run('provider')">{{say('save_service')}}</button>
      <button class="secondary-button" :disabled="busy||serviceDirty||!state.provider_version" @click="run('test')">{{say('test_saved_service')}}</button>
      <RouterLink to="/center/voice">{{say('call_assistant')}} <ArrowUpRight :size="15"/></RouterLink></footer>
    </section>
   </div>
  </main>
 </div>
</template>
<style scoped>
.assistant-page{height:100%;overflow:auto;color:var(--text);padding:clamp(12px,3vw,34px);overscroll-behavior:contain}
main{max-width:960px;margin:auto;padding-bottom:80px}
.stack{display:grid;gap:16px;margin-top:18px}
section{padding:clamp(14px,3vw,26px);background:var(--surface);border:1px solid var(--border);border-radius:20px;min-width:0}
.overview{background:linear-gradient(125deg,color-mix(in srgb,var(--accent) 12%,transparent),transparent),var(--surface)}
header,footer,.line,h2,.line span,a{display:flex;align-items:center;gap:10px;flex-wrap:wrap}
header,.line{justify-content:space-between}
.line{padding:14px 0;border-bottom:1px solid var(--border);overflow-wrap:anywhere}
footer{margin-top:20px}h1,h2,p{margin:0}h1{font-size:25px}h2{font-size:18px}
h2 svg,a,.feedback{color:var(--accent-strong)}.warn,.danger{color:var(--danger)}
p,small,.stats span,.grid label{font-size:14px;color:var(--muted-strong);line-height:1.7}p{margin-top:10px}
.grid,.stats{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,190px),1fr));gap:14px;margin-top:16px}
.stats{grid-template-columns:repeat(auto-fit,minmax(110px,1fr))}
.stats strong{display:block;font-size:30px;font-variant-numeric:tabular-nums}
.grid input{display:block;width:100%;min-width:0;margin-top:5px;padding:10px 12px;border-radius:10px;border:1px solid var(--border);background:var(--surface-subtle);color:var(--text)}
.feedback{position:sticky;top:0;padding:8px 12px;background:var(--surface);border-radius:10px;z-index:2}
</style>
