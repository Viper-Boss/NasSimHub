<script setup lang="ts">
import { audioWord } from '../i18n/audioReview'
import VoiceMeter from './VoiceMeter.vue'
import MediaPath from './MediaPath.vue'
import CallReplay from './CallReplay.vue'
import {fleetWord} from '../i18n/fleetHealth'
import { readTiming } from '../utils/callReplay'
import { pathName } from '../i18n/voiceDiagnostics'
import { hubWord, issueName } from '../i18n/hubTools'
import {sessionState} from '../state/session'
import {watch, ref,computed} from 'vue'
import {audioState} from '../state/audio'
import {quality as q, reports, loadReports,clearReports} from '../state/quality'
import {processing,saveProcessing} from '../state/voiceProcessing'
import { rating, safeQuality } from '../state/linkQuality'
import { useI18n } from 'vue-i18n'
const {locale}=useI18n()
function exportReport(){
  const blob=new Blob([JSON.stringify(safeQuality(reports.value),null,2)],{type:'application/json'})
  const link=document.createElement('a')
  link.href=URL.createObjectURL(blob)
  link.download='call-quality.json'
  link.click()
  setTimeout(()=>URL.revokeObjectURL(link.href),1000)
}
import {Activity} from '@lucide/vue'
const props=defineProps<{compact?:boolean}>()
const prefs=ref(processing())
const output=computed(()=>{
  if(q.blocked)return hubWord('blocked')
  if(['unavailable','unsupported','error'].includes(audioState.outputRoutingStatus))return hubWord('k65')
  if(!audioState.callVolume)return hubWord('muted')
  return (audioState.outputRoutingStatus==='default'?hubWord('defaultOutput'):hubWord('selectedOutput'))+' '+audioState.callVolume+'%'
})
const modes=[['echoCancellation',hubWord('k109')],['noiseSuppression',hubWord('k110')],['autoGainControl',hubWord('k111')]] as const
const bad=ref(false)
function save(){bad.value=!saveProcessing(prefs.value)}
watch(()=>sessionState.userID,()=>{if(!props.compact)loadReports()},{immediate:true,flush:'sync'})
const elapsed=(s:number)=>Math.floor(s/60)+':'+String(Math.floor(s%60)).padStart(2,'0')
const level=(v?:number|null)=>v==null?'—':Math.round(v)+'%'
const peak=(values:(number|null)[])=>{
  const known=values.filter((v):v is number=>v!=null)
  return known.length?level(Math.max(...known)):'—'
}
const ms=(v?:number|null)=>typeof v==='number'&&Number.isFinite(v)&&v>=0?Math.round(v)+' ms':'—'
const pct=(v?:number|null)=>typeof v==='number'&&Number.isFinite(v)&&v>=0&&v<=100?v.toFixed(1)+'%':'—'

type Metrics = {delay:number|null;jitter:number|null;loss:number|null;concealment?:number|null;firstAudioMs?:number|null}
function metrics(row:Metrics,live=false){
  return [
    [hubWord(live?'k118':'k130'),ms(row.delay)],
    [hubWord(live?'k119':'k131'),ms(row.jitter)],
    [hubWord(live?'k120':'k132'),pct(row.loss)],
    [hubWord('concealment'),pct(row.concealment)],
    [hubWord('firstAudio'),ms(row.firstAudioMs)]
  ]
}
</script>
<template>
  <section class="quality" :class="{mini:compact}">
    <div v-if="q.active" class="quality-live">
      <div class="quality-title"><Activity :size="16"/> {{ pathName(q.path)||hubWord('k112') }} · {{q.codec||hubWord('k113')}}</div>
      <small>{{hubWord('micStatus')}} {{q.muted?hubWord('muted'):q.recording?hubWord('capture'):hubWord('paused')}} · {{hubWord('speaker')}} {{output}}</small>
      <div v-for="(data,i) in [q.up,q.down]" :key="i" class="levels">
        <span>{{i?hubWord('k114'):hubWord('k115')}}</span>
        <div aria-hidden="true"><i v-for="(v,j) in data" :key="j" :style="{height:v==null?'0':Math.max(2,Math.sqrt(v)*10)+'%'}"/></div>
        <b>{{level(data.at(-1))}}</b>
      </div>
      <dl class="quality-metrics" :title="hubWord('qualityScope')+' '+hubWord('audioScope')">
        <div v-for="[label,value] in metrics(q,true)" :key="label"><dt>{{label}}</dt><dd>{{value}}</dd></div>
      </dl>
      <VoiceMeter v-if="q.sound" :sound="q.sound" :down-loss="q.loss" :down-jitter="q.jitter"/>
      <MediaPath v-if="q.links" :data="q.links" live />
      <small v-if="rating(q)!=null">{{fleetWord(locale,'linkEstimate')}} {{rating(q)}} / 100</small>
      <p v-if="q.issue" role="status">{{issueName(q.issue)}}</p>
    </div>
    <template v-if="!compact">
      <div class="quality-box">
        <h3>{{hubWord('k121')}}</h3><small>{{hubWord('k122')}}</small>
        <div class="toggles"><label v-for="[k,label] in modes" :key="k"><input class="ui-check" type="checkbox" v-model="prefs[k]" @change="save"/> {{label}}</label></div>
        <p v-if="bad">{{hubWord('k123')}}</p>
      </div>
      <div class="quality-box">
        <button v-if="reports.length" @click="clearReports">{{hubWord('k124')}}</button><h3>{{hubWord('k125')}}</h3>
        <small>{{hubWord('k126')}}</small>
        <small>{{hubWord('qualityScope')}} {{hubWord('audioScope')}}</small>
        <button v-if="reports.length" type="button" @click="exportReport">{{fleetWord(locale,'exportAnonymousMetrics')}}</button>
        <div v-for="r in reports" :key="r.at" class="quality-record">
          <strong>{{new Date(r.at).toLocaleString(locale)}} · {{r.seconds}} {{hubWord('k127')}}</strong>
          <small>{{pathName(r.path)||hubWord('k116')}} · {{r.codec||hubWord('k117')}} {{hubWord('k128')}} {{r.interruptions}} {{hubWord('k129')}}</small>
          <dl class="quality-metrics">
            <div v-for="[label,value] in metrics(r)" :key="label"><dt>{{label}}</dt><dd>{{value}}</dd></div>
          </dl>
          <small v-if="rating(r)!=null">{{fleetWord(locale,'linkEstimate')}} {{rating(r)}} / 100</small>
          <VoiceMeter v-if="r.sound?.up && r.sound?.down" :sound="r.sound" :down-loss="r.loss" :down-jitter="r.jitter" history/>
          <div v-if="r.history" class="history">
            <small>{{fleetWord(locale,'peakSpan')}} {{r.history.span}}</small>
            <div v-for="(series,i) in [r.history.up,r.history.down]" :key="i" class="history-channel">
              <span>{{i?hubWord('k114'):hubWord('k115')}}</span>
              <div class="history-bars" aria-hidden="true">
                <i v-for="(v,j) in series" :key="j"
                  :title="elapsed(j*r.history!.span + (readTiming(r.timing)?.setupMs ?? 0)/1000)+' · '+level(v)"
                  :style="{height:v==null?'0':Math.max(4,v)+'%'}"/>
              </div>
              <b>{{peak(series)}}</b>
            </div>
            <small>{{audioWord(locale,'peaks')}}</small>
          </div>
          <p v-else-if="r.issue">{{r.issue}}</p>
          <CallReplay :report="r" />
          <MediaPath v-if="r.links" :data="r.links" />
        </div>
        <div v-if="!reports.length" class="quality-record">{{hubWord('k133')}}</div>
      </div>
    </template>
  </section>
</template>
<style scoped>
.quality{display:grid;gap:15px;font-size:14px;color:var(--text)}
.quality-box,.quality-live{border:1px solid var(--border);border-radius:18px;background:var(--surface);padding:20px}
.mini{font-size:11px;width:100%}.mini .quality-live{padding:6px 0;border:none;background:none}
.quality-title,.levels,.toggles{display:flex;align-items:center;gap:9px;flex-wrap:wrap}
.levels{color:var(--accent);margin:7px 0}.levels+.levels{color:#19bca3}.levels b{min-width:35px;text-align:right}
.levels div{flex:1;display:flex;justify-content:flex-end;align-items:center;height:25px;gap:2px;background:linear-gradient(transparent 48%,var(--border) 48% 52%,transparent 52%)}
.levels i{background:currentColor;border-radius:2px;width:1.35%}
.quality-metrics{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,7em),1fr));gap:6px;margin:10px 0;font-variant-numeric:tabular-nums}
.quality-metrics div{padding:8px;border-radius:10px;background:color-mix(in srgb,var(--accent) 7%,transparent);min-width:0;overflow-wrap:anywhere}
.quality-metrics dt{color:var(--muted);font-size:.9em}
.quality-metrics dd{margin:3px 0 0;font-weight:650;color:var(--text)}
.mini .quality-metrics{grid-template-columns:repeat(6,minmax(0,1fr));gap:4px;margin:6px 0}
.mini .quality-metrics div{grid-column:span 2;padding:4px 2px}
.mini .quality-metrics div:nth-last-child(-n+2){grid-column:span 3}
.mini .quality-metrics dd{font-size:12px}
.quality h3{margin:0 0 8px}.quality small,.quality-record{color:var(--muted);line-height:1.65}.quality small{display:block}
.quality-record{border-top:1px solid var(--border);margin-top:15px;padding-top:15px}.quality-record strong{color:var(--text)}
.toggles{margin-top:18px;gap:16px}.toggles input{accent-color:var(--accent)}.quality p{color:#d98c21;margin:6px 0}.quality button{float:right;background:none;color:var(--accent);border:none;cursor:pointer}
.history{margin-top:8px;min-width:0;font-variant-numeric:tabular-nums}
.history-channel{display:grid;grid-template-columns:auto minmax(0,1fr) 4.2em;gap:8px;align-items:center;margin:5px 0;color:var(--accent)}
.history-channel+.history-channel{color:#19bca3}
.history-channel b{text-align:right}
.history-bars{display:flex;gap:1px;height:34px;align-items:flex-end;border-bottom:1px solid var(--border)}
.history-bars i{min-width:0;flex:1;background:currentColor;border-radius:2px 2px 0 0}
</style>
