<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Sample } from '../api/hubOps'
import { healthWord, type HealthKey } from '../i18n/hubHealth'

const props=defineProps<{ samples:Sample[];enabled:boolean }>()
const {locale}=useI18n()
const word=(key:HealthKey)=>healthWord(locale.value,key)
const metrics=['cpu','temp','ram','disk','clipDisk','databaseMs','agent','nkn','dht'] as const
type Metric=typeof metrics[number]
const pinned=ref<number>()
const cursor=computed({
  get(){
    const i=props.samples.findIndex(s=>s.at===pinned.value)
    return i<0?props.samples.length-1:i
  },
  set(i:number){pinned.value=i===props.samples.length-1?undefined:props.samples[i]?.at}
})
const selected=computed(()=>props.samples[cursor.value])
const stamp=(at:number)=>new Date(at).toLocaleString(locale.value)
const reason=(name:string)=>{
  switch(name){
    case 'cancelled':case 'high':case 'timeout':case 'offline':case 'sensor':case 'counter':
    case 'memory':case 'filesystem':case 'unconfigured':case 'failed':case 'slow':return word(name)
    default:return word('unknown')
  }
}
function reading(s:Sample,k:Metric){
  const value=s[k]
  const issue=s.issues?.[k]
  let label='—', detail=issue?reason(issue):'', ratio:number|null=null
  let alert=!!issue
  if(k==='agent'||k==='nkn'||k==='dht'){
    const state=k==='agent'?(value?'online':'offline'):value
    switch(state){
      case 'on':case 'online':case 'connected':label=word('online');ratio=100;break
      case 'disabled':case 'off':label=word('disabled');break
      case 'joining':label=word('joining');ratio=45;break
      case 'offline':case 'error':label=word(state==='offline'?'offline':'failed');ratio=10;alert=true;break
      default:label=word('unknown')
    }
    if(issue && issue!=='offline'){label=reason(issue);detail='';ratio=null}
    if(detail===label)detail=''
  }else if(typeof value==='number'&&Number.isFinite(value)){
    const db=k==='databaseMs'
    label=value.toFixed(db?2:1)+(db?' ms':k==='temp'?' °C':'%')
    ratio=db?Math.log1p(value)*100/Math.log1p(2000):value
    const bytes=k==='disk'?s.freeBytes:k==='clipDisk'?s.clipFreeBytes:null
    if(bytes!=null)detail=[detail,(bytes/2**30).toFixed(2)+' GiB '+word('free')].filter(Boolean).join(' · ')
  }else if(!issue)detail=word('unknown')
  return {label,detail,alert,height:ratio==null?null:Math.min(100,Math.max(4,ratio))}
}
const rows=computed(()=>metrics.map(key=>({
  key,name:key==='nkn'||key==='dht'?key.toUpperCase():word(key),
  current:selected.value?reading(selected.value,key):null,
  history:props.samples.map(s=>({at:s.at,...reading(s,key)}))
})))
</script>

<template>
  <section class="box">
    <h3>{{word('health')}}</h3>
    <p v-if="!enabled">{{word('paused')}}</p>
    <p v-else>{{word(samples.length?'history':'waiting')}}</p>
    <template v-if="selected">
      <label class="timeline">{{stamp(selected.at)}}
        <input v-model.number="cursor" class="ui-range" :aria-label="word('sample')" type="range"
          min="0" :max="samples.length-1" :disabled="samples.length<2">
      </label>
      <div class="cards">
        <article v-for="row in rows" :key="row.key" :class="{warn:row.current?.alert}">
          <header><span>{{row.name}}</span><strong>{{row.current?.label}}</strong></header>
          <div class="bars" aria-hidden="true">
            <i v-for="(point,index) in row.history" :key="point.at"
              :class="{empty:point.height==null,alert:point.alert,selected:index===cursor}"
              :style="{height:(point.height??5)+'%'}"
              :title="[stamp(point.at),point.label,point.detail].filter(Boolean).join(' · ')" />
          </div>
          <small v-if="row.current?.detail">{{row.current.detail}}</small>
        </article>
      </div>
    </template>
    <p>{{word('limits')}}</p>
  </section>
</template>

<style scoped>
h3,p{margin:0}
p,small,.timeline{font-size:13px;line-height:1.55;color:var(--muted)}
.timeline,header{display:flex;align-items:center;justify-content:space-between;gap:10px;flex-wrap:wrap}
.timeline input{flex:1;min-width:100px}
.cards{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(220px,100%),1fr));gap:12px}
article{background:var(--surface-subtle);padding:12px;border-radius:12px;min-width:0}
header{font-size:13px;line-height:1.4}
strong{font-size:16px;font-variant-numeric:tabular-nums}
.bars{display:flex;gap:1px;align-items:flex-end;height:32px;margin:10px 0 4px}
i{flex:1;min-width:0;max-width:10px;background:var(--accent);opacity:.6}
i.alert{background:var(--danger)}
i.empty{background:var(--muted)}
i.selected{opacity:1;outline:1px solid currentColor}
.warn strong,.warn small{color:var(--danger)}
</style>
