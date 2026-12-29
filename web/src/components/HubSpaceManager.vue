<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { writeJSON } from '../api/client'
import { hubBase } from '../api/hubExtras'
import { healthWord, type HealthKey } from '../i18n/hubHealth'
import { requestConfirmation } from '../state/confirmation'

type SpaceReport = {
  token?:string; expires?:number; clipBefore?:number; logBefore?:number
  clips:number; bytes:number; logs:number; protected:number; unavailable:number; failed:number; more:boolean
}
const props=defineProps<{dirty:boolean;disabled:boolean;revision:number}>()
const clipDays=defineModel<number>('clipDays',{required:true})
const logDays=defineModel<number>('logDays',{required:true})
const emit=defineEmits<{refresh:[]}>()
const {locale}=useI18n()
const word=(key:HealthKey)=>healthWord(locale.value,key)
const report=ref<SpaceReport>()
const busy=ref(false),error=ref(false),done=ref(false)
const locked=computed(()=>busy.value||props.disabled||props.dirty)
const stamp=(at:number)=>new Date(at).toLocaleString(locale.value)
const summary=computed(()=>{
  const v=report.value
  if(!v)return ''
  return word('clips')+' '+v.clips+' · '+v.bytes.toLocaleString(locale.value)+' B · '+word('logs')+' '+v.logs
})
let sequence=0
function invalidate(){
  sequence++
  report.value=undefined
  error.value=done.value=false
}
watch(()=>[props.dirty,props.revision,clipDays.value,logDays.value],invalidate)
onUnmounted(invalidate)
async function run(clean:boolean){
  if(locked.value)return
  const id=++sequence
  const plan=report.value
  busy.value=true
  error.value=false
  try{
    if(clean){
      if(!plan?.token || !plan.expires || Date.now()>=plan.expires)throw new Error()
      if(!await requestConfirmation({title:word('confirm'),message:summary.value,tone:'danger',confirmLabel:word('execute')}))return
      if(id!==sequence||props.disabled||props.dirty)return
    }
    report.value=undefined
    const body=clean?{action:'space-clean',name:plan?.token,confirm:true}:{action:'space-preview'}
    const result=await writeJSON(hubBase+'/action','POST',body,200,undefined,35000) as SpaceReport
    if(sequence!==id)return
    report.value=result
    done.value=clean
    if(clean)emit('refresh')
  }catch{
    if(sequence===id){report.value=undefined;error.value=true}
  }finally{busy.value=false}
}
</script>

<template>
  <section class="box">
    <h3>{{word('space')}}</h3>
    <p>{{word('scope')}}</p>
    <p>{{word('protect')}}</p>
    <div class="controls">
      <label>{{word('clipDays')}}<input v-model.number="clipDays" :disabled="busy" type="number" required min="0" max="3650" step="1"></label>
      <label>{{word('logDays')}}<input v-model.number="logDays" :disabled="busy" type="number" required min="0" max="3650" step="1"></label>
      <button type="button" class="secondary-button" :disabled="locked||(!clipDays&&!logDays)" @click="run(false)">{{word('preview')}}</button>
    </div>
    <p v-if="dirty">{{word('save')}}</p>
    <p v-if="error" class="warn" role="alert">{{word('error')}}</p>
    <div v-if="report" class="report" role="status">
      <strong>{{done?word('done'):word('preview')}} · {{summary}}</strong>
      <p v-if="report.failed" class="warn">{{word('skipped')}} · {{report.failed}}</p>
      <template v-if="!done">
        <p v-if="report.clipBefore">{{word('clips')}} · {{word('before')}} {{stamp(report.clipBefore)}}</p>
        <p v-if="report.logBefore">{{word('logs')}} · {{word('before')}} {{stamp(report.logBefore)}}</p>
        <p>{{word('protected')}} {{report.protected}} · {{word('unavailable')}} {{report.unavailable}}</p>
        <p v-if="report.more">{{word('more')}}</p>
        <template v-if="report.token">
          <p>{{word('expiry')}}</p>
          <button type="button" class="secondary-button warn" :disabled="locked" @click="run(true)">{{word('execute')}}</button>
        </template>
      </template>
    </div>
  </section>
</template>

<style scoped>
h3,p{margin:0}
p,label{font-size:13px;color:var(--muted);line-height:1.55}
.controls{display:flex;flex-wrap:wrap;gap:12px;align-items:flex-end}
label{display:grid;gap:5px;flex:1;min-width:min(170px,100%)}
input{min-width:0;width:100%;box-sizing:border-box;padding:9px;border:1px solid var(--border);border-radius:9px;background:var(--surface);color:var(--text)}
.report{display:grid;justify-items:start;gap:8px;background:var(--surface-subtle);border-radius:12px;padding:14px;overflow-wrap:anywhere}
.warn{color:var(--danger)}
</style>
