<script setup lang="ts">
import { hubWord } from '../i18n/hubTools'
import {onMounted,ref} from 'vue'
import {ShieldCheck,Download,RefreshCw,Stethoscope} from '@lucide/vue'
import {fixtureMode,writeJSON} from '../api/client'
import {hubBase} from '../api/hubExtras'
import {hubStatus,type Sample} from '../api/hubOps'
import FleetVitals from './FleetVitals.vue'
import './hubPanels.css'
type Line={number:number;state:string;registered:boolean|null;signal:number|null;sim:boolean|null;voice:boolean;sms:boolean;media:boolean;lte:boolean|null;hint:string}
type Result={wear?:'unknown'|'normal'|'warn'|'critical';lines:Line[];sample:Sample;wifi:boolean|null;calls:number|null;pending:number;deep:boolean;lastBackup?:number}
const data=ref<Result>(),working=ref(false),error=ref('')
const yn=(v:boolean|null,on=hubWord('k61'),off=hubWord('k62'))=>v==null?hubWord('k63'):v?on:off
const percent=(v:number|null)=>v==null?'—':v.toFixed(1)+'%'
function state(v:string){return ({disabled:hubWord('k64'),unavailable:hubWord('k65'),error:hubWord('k66'),active:hubWord('k10'),online:hubWord('k10'),connected:hubWord('k67'),ready:hubWord('k68'),isolated:hubWord('k69'),joining:hubWord('k70'),connecting:hubWord('k71'),offline:hubWord('k72')} as Record<string,string>)[v]??hubWord('k73')}
async function run(deep=false){
  if(working.value)return
  error.value='';working.value=true
  try{
    if(fixtureMode){
      const s=(await hubStatus()).journal.samples!.at(-1)!
      data.value={sample:s,deep,wifi:null,pending:0,calls:0,lines:Object.values(s.signals).map((signal,i)=>({number:i+1,state:'',registered:true,sim:true,signal,voice:true,media:true,sms:true,lte:null,hint:hubWord('k74')}))}
    }else data.value=await writeJSON(hubBase+'/action','POST',{action:deep?'inspect':'diagnose'},200,undefined,35000) as Result
  }catch{error.value=hubWord('k75');data.value=undefined}
  finally{working.value=false}
}
function download(){
  if(!data.value)return
  const {sample:s,lines,calls,wifi,pending}=data.value
  const report={at:s.at,agent:s.agent,nkn:s.nkn,dht:s.dht,peers:s.peers,temp:s.temp,ram:s.ram,disk:s.disk,wear:data.value.wear??'unknown',calls,wifi,pending,lines:lines.map(l=>({number:l.number,registered:l.registered,sim:l.sim,signal:l.signal,voice:l.voice,sms:l.sms,lte:l.lte,media:l.media}))}
  const a=document.createElement('a')
  a.href=URL.createObjectURL(new Blob([JSON.stringify(report,null,2)],{type:'application/json'}))
  a.download='NasSimHub-health-'+s.at+'.json';a.click();setTimeout(()=>URL.revokeObjectURL(a.href),1000)
}
onMounted(()=>run())
</script>
<template>
<div class="hub-tools">
 <div class="hub-card hub-banner">
  <div class="hub-row hub-between"><h2 class="hub-row"><ShieldCheck :size="22"/> {{hubWord('k88')}}</h2>
   <div class="hub-row"><button class="hub-btn" @click="run()" :disabled="working"><RefreshCw :size="15"/> {{hubWord('k89')}}</button><button class="hub-btn hub-cta" :disabled="working||!!data?.calls" @click="run(true)"><Stethoscope :size="16"/>{{working?hubWord('k76'):hubWord('k77')}}</button></div>
  </div>
  <p>{{hubWord('k90')}}</p>
  <p v-if="fixtureMode">{{hubWord('k91')}}</p>
  <p v-if="error" role="alert" class="hub-warn">{{error}}</p>
  <div v-if="data" class="hub-grid">
   <div class="hub-stat"><small>{{hubWord('k92')}}</small><strong :class="data.sample.agent?'hub-good':'hub-warn'">{{yn(data.sample.agent,hubWord('k67'),hubWord('k72'))}}</strong></div>
   <div class="hub-stat"><small>{{hubWord('k93')}}</small><strong>{{data.lines.length}} / {{data.calls??'—'}}</strong></div>
   <div class="hub-stat"><small>{{hubWord('k94')}}</small><strong>{{data.sample.temp==null?'—':data.sample.temp.toFixed(1)+' °C'}}</strong></div>
   <div class="hub-stat"><small>{{hubWord('k95')}}</small><strong>{{percent(data.sample.ram)}} / {{percent(data.sample.disk)}}</strong></div>
   <div class="hub-stat"><small>{{hubWord('k96')}}</small><strong>{{data.pending}}</strong></div>
   <div class="hub-stat"><small>{{hubWord('lastBackup')}}</small><strong>{{data.lastBackup?new Date(data.lastBackup).toLocaleDateString():'—'}}</strong></div>
  </div>
 </div>
 <FleetVitals />
 <template v-if="data">
  <div class="hub-card">
   <div class="hub-row hub-between"><h3>{{hubWord('k97')}}</h3><small>{{new Date(data.sample.at).toLocaleString('zh-CN')}}</small></div>
   <p v-if="!data.lines.length" class="hub-tip">{{data.sample.agent?hubWord('k78'):hubWord('k79')}}</p>
   <div class="hub-rule" v-for="l in data.lines" :key="l.number">
    <div class="hub-row hub-between"><b>{{hubWord('k98')}} {{l.number}} · {{yn(l.registered,hubWord('k80'),hubWord('k81'))}}</b><span>{{l.signal==null?hubWord('k15'):l.signal+'%'}} · {{l.hint}}</span></div>
    <p>SIM {{yn(l.sim,hubWord('k82'),hubWord('k83'))}} {{hubWord('k99')}} {{yn(l.voice)}} {{hubWord('k100')}} {{yn(l.sms)}} {{hubWord('k101')}} {{yn(l.media)}} {{hubWord('k102')}} {{yn(l.lte,hubWord('k84'),hubWord('k9'))}}</p>
   </div>
   <div class="hub-grid">
    <div class="hub-stat"><small>NKN</small><b>{{state(data.sample.nkn)}}</b></div>
    <div class="hub-stat"><small>DHT · {{data.sample.peers}} {{hubWord('k103')}}</small><b>{{state(data.sample.dht)}}</b></div>
    <div class="hub-stat"><small>{{hubWord('k104')}}</small><b>{{!data.deep?hubWord('k85'):yn(data.wifi,hubWord('k86'),hubWord('k87'))}}</b></div>
   </div>
   <div class="hub-row hub-between"><small>{{hubWord('wear')}}</small><b :class="{'hub-warn':data.wear==='warn'||data.wear==='critical'}">{{hubWord(({normal:'healthy',warn:'wearWarn',critical:'wearCritical',unknown:'k63'} as const)[data.wear??'unknown'])}}</b></div>
   <small>{{hubWord('k105')}}</small>
   <div class="hub-row"><RouterLink class="hub-btn" to="/devices">{{hubWord('k106')}}</RouterLink><RouterLink class="hub-btn" to="/center/operations">{{hubWord('k107')}}</RouterLink><button class="hub-btn" @click="download"><Download :size="15"/>{{hubWord('k108')}}</button></div>
  </div>
 </template>
</div>
</template>
