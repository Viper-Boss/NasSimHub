<script setup lang="ts">
import { screeningWord } from '../i18n/callScreening'
import { migrationWords } from '../i18n/migrationWords'
import { hubWord } from '../i18n/hubTools'
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, onBeforeRouteUpdate, useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { BellRing,RefreshCw,Activity,ShieldCheck,HardDriveDownload,Radio,Download,Save,CheckCheck,Headphones,FileText,Database,ChevronRight,ShieldAlert,Voicemail } from '@lucide/vue'
import { fixtureMode, getForwarderSettings } from '../api/client'
import { getHubData, putHubData } from '../api/hubExtras'
import { defaults, hubStatus, runHubAction, safeReport, verifyHubBackup, phoneList, type HubBackupDrillReport, type HubStatus, type HubOptions } from '../api/hubOps'
import { opsText } from '../i18n/hubOps'
import { rotationPreview } from '../api/hubOps'
import { requestConfirmation } from '../state/confirmation'
import MailboxClip from './MailboxClip.vue'
import CallScreening from './CallScreening.vue'
import CommunicationTimeline from './CommunicationTimeline.vue'
import HubSystemTrends from './HubSystemTrends.vue'
import HubSpaceManager from './HubSpaceManager.vue'
import SelectControl from './SelectControl.vue'
const props = defineProps<{tab:string}>()
const route = useRoute()
const eventNotice = computed(() => {
  const at = route.query.notice
  return props.tab === 'operations' && typeof at === 'string' && /^[1-9]\d{0,15}$/.test(at)
    && Number.isSafeInteger(Number(at)) ? Number(at) : undefined
})
const {locale}=useI18n()
const copyText = computed(() => migrationWords(locale.value))
const confirmStep=(title:string)=>requestConfirmation({title})
const t=computed(()=>opsText(locale.value))
const form=ref(defaults())
type AnswerMode = 'manual' | 'mailbox' | 'assistant'
const answerMode = computed<AnswerMode>(() =>
  form.value.mailbox ? 'mailbox' : form.value.assistant ? 'assistant' : 'manual'
)
const answerOptions = computed(() => [
  { id: 'manual', label: t.value.manual, detail: t.value.manualHint },
  { id: 'mailbox', label: t.value.customClip, detail: t.value.clipHint },
  { id: 'assistant', label: t.value.aiMode, detail: t.value.voiceHint }
] as const)
const missingVoice = computed(() => {
  const v = form.value
  if (v.mailbox && !status.value?.greetingReady) return t.value.needClip
  if (v.mailbox && v.localVoiceASR && !status.value?.localVoiceReady) return t.value.asrHint
  if ((v.assistant || v.screening.lookup) && !status.value?.callConsent) return screeningWord(locale.value, 'consent')
  if (v.assistant && !status.value?.localAssistantReady) return screeningWord(locale.value, 'configure')
  if (v.screening.lookup && !status.value?.spamLookupReady) return t.value.invalid
  return ''
})
function selectAnswerMode(mode: AnswerMode) {
  const v = form.value
  v.mailbox = mode === 'mailbox'
  v.assistant = mode === 'assistant'
  if (!v.mailbox) v.localVoiceASR = false
  if (!v.assistant) {
    v.pushSummary = false
    if (!v.greeting.trim()) v.greeting = defaults().greeting
  }
  if (mode === 'manual') v.voiceNotify = false
}
function changeChannel(value: string) {
  form.value.channel = value
  form.value.fallback = ''
  if (!value) {
    form.value.voiceNotify = false
    form.value.pushSummary = false
    form.value.daily = false
  }
}
const revision=ref(-1)
const drillResult=ref<HubBackupDrillReport|null>(null)
const drillArchive=ref('')
async function runVerify(name:string){
  if(working.value||fixtureMode)return
  working.value=true;error.value='';note.value='';drillResult.value=null;drillArchive.value=name
  try{drillResult.value=await verifyHubBackup(name);note.value=drillResult.value.verified?t.value.verifyOk:t.value.verifyBad}
  catch{error.value=t.value.verifyErr}
  finally{working.value=false;await refresh().catch(()=>{error.value=t.value.error})}
}
const status=ref<HubStatus>()
const rotation=computed(()=>rotationPreview(status.value?.backups??[],form.value.keep))
const lastDrill=computed(()=>status.value?.journal.lastDrill)
const targets=ref<{value:string;label:string}[]>([])
const channels=computed(()=>[{value:'',label:t.value.local},...targets.value])
const working=ref(false),error=ref(''),note=ref(''),saved=ref(''),vip=ref(''),deny=ref('')
const payload=computed<HubOptions>(()=>({...form.value,fallback:form.value.channel?form.value.fallback??'':'',daily:form.value.daily&&!!form.value.channel,pushSummary:form.value.pushSummary&&!!form.value.channel,vip:phoneList(vip.value),deny:phoneList(deny.value)}))
const dirty=computed(()=>revision.value>=0 && JSON.stringify(payload.value)!==saved.value)
const samples=computed(()=>status.value?.journal.samples??[])
const latest=computed(()=>samples.value.at(-1))
const alerts=computed(()=>Object.values(status.value?.journal.warnings??{}).filter(Boolean).length)
const signals=computed(()=>Array.from(new Set(samples.value.flatMap(s=>Object.keys(s.signals??{})))))
const events=computed(()=>status.value?.journal.events??[])
const date=(value:number)=>value?new Date(value).toLocaleString(locale.value,{month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit'}):'—'
const network=(v?:string)=>!v?'—':({disabled:t.value.stateOff,unavailable:t.value.unavailable,error:t.value.fault,active:t.value.on,joining:t.value.joining,online:t.value.on,connected:t.value.on} as Record<string,string>)[v]??v
const repairOptions=computed(()=>[0,1,2,3].map(n=>({value:String(n),label:n?n+' '+t.value.times:t.value.disableRepair})))
function currentZone(){form.value.zone=Intl.DateTimeFormat().resolvedOptions().timeZone}
let seq=0
function unpack(doc:{value:HubOptions;revision:number}){
  form.value={...defaults(),...doc.value,fallback:doc.value.fallback??''}
  const rules=doc.value.screening
  form.value.screening={...defaults().screening,...rules,directory:rules?.directory??[],marks:rules?.marks??[]}
  vip.value=(doc.value.vip??[]).join('\n')
  deny.value=(doc.value.deny??[]).join('\n')
  saved.value=JSON.stringify(payload.value)
  revision.value=doc.revision
}
async function refresh(){
  const n=++seq
  const data=await hubStatus()
  if(n===seq)status.value=data
}
function refreshJournal(){
  if(!working.value && !fixtureMode) void refresh().catch(()=>{error.value=t.value.error})
}
watch(eventNotice, at => {
  if (at && !events.value.some(event => event.at === at)) refreshJournal()
})
async function load(){
  if(working.value||(dirty.value&&!await confirmStep(t.value.confirmDiscard)))return
  error.value='';note.value='';working.value=true
  try{
    const [doc,list]=await Promise.all([getHubData('ops',defaults()),getForwarderSettings(),refresh()])
    unpack(doc)
    targets.value=list.settings.forwarders.filter(f=>f.enabled).map(f=>({value:f.id,label:f.name+' · '+f.type}))
  }catch{error.value=t.value.error}
  finally{working.value=false}
}
async function save(){
  if(!dirty.value||working.value)return
  if (missingVoice.value) {error.value=missingVoice.value;return}
  const p=payload.value
  if(!Number.isInteger(p.keep)||p.keep<1||p.keep>10||!Number.isInteger(p.drillDays)||p.drillDays<0||p.drillDays>30){error.value=t.value.invalid;return}
  const phones=[...p.vip,...p.deny]
  error.value='';note.value=''
  try{new Intl.DateTimeFormat('en',{timeZone:p.zone})}catch{error.value=t.value.invalid;return}
  if((p.maintenance&&(!p.maintenanceFrom||!p.maintenanceTo||p.maintenanceFrom===p.maintenanceTo))||(p.quiet&&p.from===p.to)||phones.some(s=>!/^\+?\d{3,20}$/.test(s))||!p.greeting.trim()||((p.daily||p.pushSummary||p.voiceNotify)&&!p.channel)||(p.channel&&!targets.value.some(x=>x.value===p.channel))){error.value=t.value.invalid;return}
  if((p.mailbox||p.repair||p.assistant||p.backup||p.drillDays||p.filter||p.screening.lookup||p.screening.rejectLocal||p.heartbeat||p.channel)&&!await confirmStep(t.value.confirmRisk))return
  working.value=true
  try{unpack(await putHubData('ops',p,revision.value));note.value=t.value.saved;await refresh()}catch{error.value=t.value.conflict}
  finally{working.value=false}
}
async function action(cmd:'read'|'backup'|'clear-inbox'){
  if(working.value||fixtureMode)return
  const prompt=cmd==='backup'?t.value.askBackup:cmd==='clear-inbox'?t.value.askClear:''
  if(prompt&&!await confirmStep(prompt))return
  note.value='';error.value='';working.value=true
  try{
    await runHubAction(cmd)
    note.value=t.value.done
  }catch{error.value=t.value.failed}
  finally{working.value=false;await refresh().catch(()=>{error.value=t.value.error})}
}
function download(){
  if(!status.value)return
  const url=URL.createObjectURL(new Blob([safeReport(status.value)],{type:'application/json'}))
  const a=document.createElement('a');a.href=url;a.download='NasSimHub-'+Date.now()+'.json';a.click()
  setTimeout(()=>URL.revokeObjectURL(url),2000)
}
function canLeave(){return !dirty.value||confirmStep(t.value.confirmDiscard)}
onBeforeRouteLeave(canLeave)
onBeforeRouteUpdate(async(to,from)=>{if(to.params.tab!==from.params.tab&&dirty.value){if(!await canLeave())return false;unpack({value:JSON.parse(saved.value),revision:revision.value})}error.value='';note.value='';return true})
let timer=0
onMounted(()=>{void load();timer=window.setInterval(()=>{if(!document.hidden&&!working.value&&!fixtureMode)void refresh().catch(()=>{error.value=t.value.error})},60000)})
onUnmounted(()=>{seq++;window.clearInterval(timer)})
</script>

<template>
<form class="ops" @submit.prevent="save">
  <header class="toolbar">
    <h2><component :is="tab==='operations'?Activity:tab==='voice'?Voicemail:Database" :size="21"/>{{ tab==='operations'?t.title:tab==='voice'?t.voice:t.archive }}</h2>
    <button type="button" class="secondary-button" :disabled="working" @click="load"><RefreshCw :size="15"/>{{ dirty?t.discard:t.refresh }}</button>
  </header>
  <p v-if="fixtureMode" class="tip">{{ t.demo }}</p>
  <div v-if="revision<0" role="status" class="box">{{error||t.saving}}</div>
  <fieldset v-else :disabled="working">
    <template v-if="tab==='operations'">
      <HubSystemTrends :samples="samples" :enabled="form.enabled" />
      <div class="telemetry">
        <div><span>{{t.agent}}</span><strong>{{!latest?'—':latest.agent?t.on:t.offline}}</strong><small>{{latest?.lines??'—'}} {{t.lines}}</small></div>
        <div><span>NKN</span><strong>{{network(latest?.nkn)}}</strong><small>{{latest?date(latest.at):t.noHistory}}</small></div>
        <div><span>DHT</span><strong>{{network(latest?.dht)}}</strong><small>{{latest?.peers??'—'}} {{t.peers}}</small></div>
        <div><span>{{t.current}}</span><strong :class="{warn:alerts}">{{latest?alerts:'—'}}</strong><small>{{latest?.bluetooth||t.noHistory}}</small></div>
      </div>
      <div class="columns">
        <section class="box">
          <h3><Radio :size="18"/>{{t.signals}}<small>{{ t.window }}</small></h3>
          <div v-for="(name,i) in signals" :key="name" class="graph" :class="{purple:i%2}">
            <span>{{name}}</span>
            <div><i v-for="s in samples" :key="s.at" :style="{height:Math.max(2,Math.min(100,s.signals?.[name]??0))+'%',opacity:s.signals?.[name]==null?0:1}" :title="date(s.at)+' · '+(s.signals?.[name]??'—')+'%'"/></div>
            <b>{{latest?.signals[name]??'—'}}%</b>
          </div>
          <p v-if="!signals.length" class="empty">{{latest?t.noSignal:t.absent}}</p>
          <label class="check"><input v-model="form.enabled" type="checkbox" class="ui-check">{{t.monitor}}</label>
          <p>{{ t.monitorHint }} {{t.nextMinute}}</p>
          <div class="row">
            <label>{{t.temp}}<input v-model.number="form.temp" type="number" min="40" max="110" required></label>
            <label>{{t.ram}}<input v-model.number="form.ram" type="number" min="50" max="99" required></label>
            <label>{{t.disk}}<input v-model.number="form.disk" type="number" min="50" max="99" required></label>
          </div>
          <label>{{ t.repair }}</label>
          <SelectControl :model-value="String(form.repair)" :label="t.repair" :options="repairOptions" :disabled="!form.enabled" @update:model-value="form.repair=Number($event)"/>
          <p>{{ t.repairHint }}</p>
        </section>
        <section class="box">
          <h3><BellRing :size="18"/>{{ t.notify }}</h3>
          <SelectControl :model-value="form.channel" @update:model-value="changeChannel" :options="channels" :label="t.channel"/>
          <SelectControl v-if="form.channel" :model-value="form.fallback??''" @update:model-value="form.fallback=$event" :label="hubWord('k208')" :options="[{value:'',label:hubWord('k207')},...targets.filter(v=>v.value!==form.channel)]"/>
          <p>{{hubWord('k209')}}</p>
          <p>{{ t.channelHint }} <RouterLink to="/communication/forwarding">{{t.setup}} ›</RouterLink></p>
          <label class="check"><input v-model="form.daily" type="checkbox" class="ui-check" :disabled="(!form.enabled||!form.channel)&&!form.daily">{{ t.daily }}</label>
          <label class="check"><input v-model="form.heartbeat" type="checkbox" class="ui-check" :disabled="!form.enabled||(!status?.heartbeatReady&&!form.heartbeat)">{{ t.beat }}</label>
          <p>{{ t.beatHint }} <span v-if="status?.journal.beat">{{t.lastBeat}} {{date(status.journal.beat)}}</span></p>
          <label class="check"><input v-model="form.quiet" type="checkbox" class="ui-check">{{t.quiet}}</label>
          <div v-if="form.quiet" class="row">
            <label>{{t.from}}<input v-model.number="form.from" type="number" min="0" max="23" required></label>
            <label>{{t.to}}<input v-model.number="form.to" type="number" min="0" max="23" required></label>
          </div>
          <label class="check"><input v-model="form.maintenance" type="checkbox" class="ui-check">{{t.maintenanceWindow}}</label>
          <div v-if="form.maintenance" class="row">
            <label>{{t.windowStart}}<input v-model="form.maintenanceFrom" type="time" required></label>
            <label>{{t.windowEnd}}<input v-model="form.maintenanceTo" type="time" required></label>
          </div>
          <p>{{t.windowHint}}</p>
          <div class="row"><label>{{ t.zone }}<input v-model.trim="form.zone" type="text" required maxlength="80"></label><button type="button" class="secondary-button" @click="currentZone">{{ t.localZone }}</button></div>
          <p>{{ t.quietHint }}</p>
        </section>
      </div>
      <HubSpaceManager v-model:clip-days="form.clipDays" v-model:log-days="form.logDays" :dirty="dirty"
        :disabled="fixtureMode||working||!!status?.busy" :revision="revision" @refresh="refreshJournal" />
    </template>
    <template v-if="tab==='backup'">
      <div class="columns">
        <section class="box"><h3><HardDriveDownload :size="19"/>{{ t.archive }}</h3>
          <p>{{ t.backupHint }}</p><p>{{t.path}}</p>
          <label class="check"><input v-model="form.backup" class="ui-check" type="checkbox">{{t.scheduled}}</label>
          <label v-if="form.backup">{{t.backupTime}} · {{form.zone}}<input v-model="form.backupAt" type="time"></label>
          <label class="check"><input v-model="form.incremental" class="ui-check" type="checkbox">{{t.incremental}}</label>
          <p v-if="form.incremental || status?.backups.some(item=>item.incremental)">{{t.incHint}}</p>
          <label class="check"><input v-model="form.recordings" class="ui-check" type="checkbox">{{t.include}}</label>
          <label>{{t.keep}}<input v-model.number="form.keep" type="number" min="1" max="10" required></label>
          <details v-if="rotation.length" class="warn">
            <summary class="ui-disclosure-summary">{{t.rotate}} · {{rotation.length}}</summary>
            <div v-for="item in rotation" :key="item.name">{{item.name}}</div>
          </details>
          <label>{{t.drillDays}}<input v-model.number="form.drillDays" type="number" min="0" max="30" required></label>
          <p>{{t.drillHint}}</p>
          <p v-if="status?.journal.warnings?.drill && !status.backups.length" class="warn">{{t.waitingBackup}}</p>
          <div v-if="lastDrill" class="history" :class="{warn: !lastDrill.verified || lastDrill.counts.missing_recording_files}">
            <b>{{t.lastDrill}} · {{lastDrill.auto?t.autoDrill:t.manualDrill}} · {{date(lastDrill.at)}}</b>
            <small>{{lastDrill.name}} · {{lastDrill.verified?t.verifyOk:t.verifyBad}}</small>
            <small v-if="lastDrill.verified">{{t.contactsLbl}} {{lastDrill.counts.contacts}} · {{t.messagesLbl}} {{lastDrill.counts.messages}} · {{t.callsLbl}} {{lastDrill.counts.calls}} · {{t.recIndex}} {{lastDrill.counts.recording_index_count}} · {{t.playableLbl}} {{lastDrill.structural}} · {{t.recMissing}} {{lastDrill.counts.missing_recording_files}}</small>
          </div>
          <p class="warn">{{t.backupWarning}}</p>
        </section>
        <section class="box">
          <h3><Database :size="18"/>{{t.backups}}</h3>
          <p>{{t.when}} · {{ status?.journal.lastBackup?date(status.journal.lastBackup):t.never }}</p>
          <p v-if="status?.backupSummary">{{t.keepLimit}} {{status.backupSummary.retention_count}} · {{t.archiveCount}} {{status.backupSummary.archive_count}} · {{t.totalSize}} {{(status.backupSummary.total_bytes/1048576).toFixed(2)}} MiB</p>
          <p v-if="status?.backupSummary?.last_error" class="warn">{{t.lastFail}} ({{status.backupSummary.last_failed_at?date(status.backupSummary.last_failed_at):'—'}}): {{status.backupSummary.last_error}}</p>
          <button type="button" class="secondary-button" :disabled="fixtureMode||status?.busy||dirty" @click="action('backup')"><HardDriveDownload :size="16"/>{{t.backupNow}}</button>
          <div v-for="item in status?.backups" :key="item.name" class="history">
            <b>{{date(item.at)}}</b><span>{{(item.size/1048576).toFixed(2)}} MiB</span>
            <small>{{item.name}} · {{item.has_manifest?t.verifiedTag:t.noManifest}}</small>
            <small v-if="item.incremental">{{t.incremental}} · {{t.reuse}} {{item.reused_files??0}}</small>
            <details v-if="item.counts">
              <summary class="ui-disclosure-summary">{{t.preview}}</summary>
              <small>{{t.contactsLbl}} {{item.counts.contacts}} · {{t.messagesLbl}} {{item.counts.messages}} · {{t.callsLbl}} {{item.counts.calls}} · {{t.settingsCount}} {{item.counts.settings_files}}</small>
            </details>
            <small v-if="item.has_manifest">{{t.recIndex}} {{item.recording_index_count??0}} · {{t.recFiles}} {{item.recording_files_included??0}}<template v-if="(item.missing_recording_files??0)>0"> · {{t.recMissing}} {{item.missing_recording_files}}</template></small>
            <button type="button" class="secondary-button" :disabled="fixtureMode||working||status?.busy" @click="runVerify(item.name)">{{t.verifyBtn}}</button>
          </div>
          <div v-if="drillResult" class="history">
            <b>{{drillArchive}} · {{drillResult.verified?t.verifyOk:t.verifyBad}} (SQLite: {{drillResult.sqlite_integrity}})</b>
            <small>{{t.contactsLbl}} {{drillResult.counts.contacts}} · {{t.messagesLbl}} {{drillResult.counts.messages}} · {{t.callsLbl}} {{drillResult.counts.calls}} · {{t.recIndex}} {{drillResult.counts.recording_index_count}} · {{t.playableLbl}} {{drillResult.structural_audio_files}}</small>
            <p v-for="w in drillResult.warnings" :key="w" class="warn">{{w}}</p>
            <small v-for="item in drillResult.reauthorization_required" :key="item">{{t.migrationNote}}: {{item}}</small>
          </div>
          <details class="migration-tip">
            <summary class="ui-disclosure-summary">{{copyText.title}}</summary>
            <p>{{copyText.hint}}</p>
            <code>modemdeck migration -h</code>
            <p>docs/operations/nas-migration.md</p>
          </details>
          <p v-if="status?.backupSummary?.reauthorization_required?.length" class="warn">{{t.reauthHint}}: {{status.backupSummary.reauthorization_required.join(' / ')}}</p>
        </section>
      </div>
    </template>
    <template v-if="tab==='voice'">
      <div class="columns">
        <section class="box">
          <h3><Headphones :size="19"/>{{t.answerMode}}</h3>
          <div class="voice-modes" role="radiogroup" :aria-label="t.answerMode">
            <label v-for="item in answerOptions" :key="item.id" :class="{ selected: answerMode===item.id }">
              <input type="radio" class="ui-radio" name="answer-mode" :value="item.id"
                     :checked="answerMode===item.id" @change="selectAnswerMode(item.id)"/>
              <span><strong>{{item.label}}</strong><small>{{item.detail}}</small></span>
            </label>
          </div>
          <template v-if="form.mailbox">
            <MailboxClip id="greeting" :ready="!!status?.greetingReady" @refresh="refreshJournal"/>
            <label class="check"><input v-model="form.localVoiceASR" class="ui-check" type="checkbox" :disabled="!status?.localVoiceReady&&!form.localVoiceASR">{{t.localOnly}}</label>
            <p v-if="!status?.localVoiceReady&&!form.localVoiceASR">{{t.asrHint}}</p>
          </template>
          <template v-if="form.assistant">
            <label>{{t.greeting}}<textarea v-model="form.greeting" rows="2" maxlength="220" required /></label>
            <p>{{screeningWord(locale, 'disclosure')}}</p>
            <b v-if="status?.localAssistantReady&&!dirty" class="badge">{{status.voiceReady?t.ready:t.waiting}}</b>
          </template>
          <p v-if="missingVoice" class="warn" role="status">{{missingVoice}}</p>
          <template v-if="answerMode!=='manual'">
            <label class="check"><input v-model="form.unknownOnly" class="ui-check" type="checkbox">{{t.unknown}}</label>
            <div class="row">
              <label>{{t.delay}}<input v-model.number="form.delay" min="5" max="60" type="number" required></label>
              <label>{{t.limit}}<input v-model.number="form.duration" min="30" max="300" type="number" required></label>
            </div>
            <SelectControl :model-value="form.channel" @update:model-value="changeChannel" :label="t.channel" :options="channels"/>
            <p>{{ t.channelHint }}</p>
            <label class="check"><input v-model="form.voiceNotify" class="ui-check" type="checkbox" :disabled="!form.channel&&!form.voiceNotify">{{t.pushNotice}}</label>
            <label v-if="form.assistant" class="check"><input v-model="form.pushSummary" class="ui-check" type="checkbox" :disabled="!form.channel&&!form.pushSummary">{{t.summary}}</label>
          </template>
        </section>
        <section class="box">
          <h3><ShieldCheck :size="19"/>{{t.policy}}</h3>
          <p>{{ t.lineScope }} · {{ t.phoneHint }}</p>
          <label>{{ t.vip }}<textarea v-model="vip" rows="3" placeholder="+86…" /></label>
          <label class="check"><input v-model="form.filter" class="ui-check" type="checkbox">{{t.block}}</label>
          <label>{{t.deny}}<textarea v-model="deny" rows="3" :required="form.filter" /></label>
          <CallScreening v-model="form.screening" :ready="!!status?.spamLookupReady" />
          <p>{{screeningWord(locale, 'scope')}}</p>
          <p class="warn">{{t.consent}}</p>
          <section class="record-tools">
            <h3><FileText :size="18"/>{{t.asr}}</h3>
            <RouterLink to="/recordings"><ChevronRight :size="15"/>{{t.choose}}</RouterLink>
          </section>
        </section>
      </div>
      <section class="box"><h3><Voicemail :size="18"/>{{t.inbox}}<button v-if="status?.inbox?.length" type="button" class="text-button" @click="action('clear-inbox')">{{t.clear}}</button></h3>
        <p>{{t.noteHint}}</p>
        <div v-if="!status?.inbox?.length" class="empty">{{t.noNotes}}</div>
        <article v-for="item in status?.inbox" :key="item.voice_id||item.call+item.at">
          <b>{{item.source}} · {{date(item.at)}}</b><p>{{item.summary||(item.transcript?t.noSummary:t.audioOnly)}}</p>
          <MailboxClip v-if="item.voice_id" :id="item.voice_id" ready @refresh="refreshJournal"/>
          <div v-if="item.tasks?.length"><strong>{{t.actions}}</strong><ul><li v-for="task in item.tasks" :key="task">{{task}}</li></ul></div>
          <details v-if="item.transcript"><summary class="ui-disclosure-summary">{{t.text}}</summary><p>{{item.transcript}}</p></details>
          <RouterLink v-if="item.segment" to="/recordings"><ChevronRight :size="15"/>{{t.asr}}</RouterLink>
        </article>
      </section>
    </template>
    <section v-if="tab!=='voice'" class="box">
      <h3><ShieldAlert :size="18"/>{{t.timeline}}<button class="text-button" type="button" :disabled="fixtureMode||!events.length" @click="action('read')"><CheckCheck :size="15"/>{{t.read}}</button></h3>
      <CommunicationTimeline @refresh="refreshJournal" :events="events" :notice="eventNotice" :read-at="status?.journal.readAt ?? 0" />
      <button type="button" class="secondary-button" @click="download"><Download :size="15"/>{{ t.download }}</button><p>{{ t.exportHint }}</p>
    </section>
    <footer v-if="dirty||error||working||note"><span v-if="error" role="alert" class="warn">{{error}}</span><span v-else role="status">{{ working?t.saving:dirty?t.pending:note }}</span>
      <button class="primary-button" :disabled="working||!dirty" type="submit"><Save :size="16"/>{{ t.save }}</button>
    </footer>
  </fieldset>
</form>
</template>
<style scoped>
.ops,.ops fieldset,.box,.record-tools{display:flex;flex-direction:column;min-width:0;gap:15px}
.ops fieldset{border:0;padding:0;margin:0}
.toolbar,.ops h2,.ops h3,.ops footer,.row,.event,.history,.ops .check{display:flex;gap:10px;align-items:center;flex-wrap:wrap}
.toolbar,.ops footer{justify-content:space-between}
.ops h2,.ops h3,.ops p{margin:0}
.ops h2{font-size:19px}.ops h3{font-size:16px}.ops h3>svg,.ops h2>svg,.ops a,.fresh span{color:var(--accent)}
.ops h3>small,.ops h3>button,.event small{margin-left:auto}
.ops p,.ops small,.empty{font-size:13px;color:var(--muted);line-height:1.65;overflow-wrap:anywhere;font-weight:400}
.box,.telemetry>div,.ops footer{background:var(--surface);border:1px solid var(--border);border-radius:17px;padding:clamp(15px,1.7vw,23px);align-items:stretch}
.telemetry,.columns{display:grid;gap:15px;grid-template-columns:repeat(2,minmax(0,1fr))}
.telemetry{grid-template-columns:repeat(4,minmax(0,1fr))}
.telemetry>div{display:grid;gap:6px;font-size:13px;color:var(--muted);background:linear-gradient(125deg,var(--surface),var(--surface-subtle))}
.telemetry strong{font-size:19px;color:var(--text)}
.telemetry>div:first-child{background:linear-gradient(125deg,var(--accent-soft),var(--surface))}
.ops label{display:grid;min-width:0;gap:7px;color:var(--muted-strong);font-size:13px}
.ops .check{cursor:pointer;color:var(--text);font-size:14px;flex-wrap:nowrap}
.voice-modes { display:grid; gap:9px; }
.voice-modes label { display:flex; gap:12px; padding:13px; border:1px solid var(--border); border-radius:13px; cursor:pointer; }
.voice-modes .selected { background:var(--accent-soft); border-color:var(--accent); }
.voice-modes input { flex-shrink:0; margin-top:2px; }
.voice-modes strong { font-size:14px; color:var(--text); }
.voice-modes .selected strong { color:var(--accent-strong); }
.voice-modes small { display:block; margin-top:4px; }
.ops input:not([type=checkbox]):not([type=radio]),.ops textarea{box-sizing:border-box;width:100%;min-width:0;color:var(--text);font:inherit;background:var(--surface-subtle);border:1px solid var(--border-strong);border-radius:10px;padding:10px;resize:vertical}
.row{align-items:flex-end}.row label{flex:1;min-width:85px}
.ops .tip,.ops .badge{background:var(--accent-soft);color:var(--accent);border-radius:12px;font-size:13px;padding:9px 14px}
.ops .badge{align-self:flex-start}.ops .warn{color:var(--warning,#efa745)}
.event,.history,.ops article,.record-tools{border-top:1px solid var(--border);padding-top:13px;font-size:13px;overflow-wrap:anywhere}
.scroll{max-height:265px;overflow:auto}.event{padding-block:12px}.event i{width:7px;height:7px;border-radius:50%;background:var(--muted)}
.event .ok{background:var(--success)}.event .warning{background:#ffae50}.event span{flex:1;min-width:140px}
.graph{display:grid;grid-template-columns:auto 1fr 43px;gap:12px;align-items:center;font-size:12px}
.graph>div{height:46px;display:flex;gap:1px;align-items:end;overflow:hidden}.graph i{flex:1;min-width:0;background:linear-gradient(var(--accent),var(--accent-soft));border-radius:3px}.purple i{background:linear-gradient(#a789ef,#7063bd55)}
.ops article p{white-space:pre-wrap;margin-block:8px}.ops summary{cursor:pointer}.ops a{display:inline-flex;align-items:center}.ops footer{position:sticky;bottom:10px;z-index:3;padding:12px 16px;align-items:center;box-shadow:0 4px 21px #0002;font-size:13px;color:var(--muted)}
.ops footer span{flex:1;min-width:80px}.empty{padding:12px 0}.ops button:disabled{cursor:not-allowed;opacity:.6}
@media(max-width:1100px){.columns{grid-template-columns:minmax(0,1fr)}.telemetry{grid-template-columns:repeat(2,minmax(0,1fr))}}
@media(max-width:860px){.telemetry,.columns,.ops,.ops fieldset{gap:10px}.ops footer{bottom:6px}.ops h2{font-size:17px}.telemetry>div{padding:12px}}
</style>
