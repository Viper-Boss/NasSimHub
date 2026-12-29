<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { firstRun, guideTitle } from '../i18n/firstRun'
import SelectControl from '../components/SelectControl.vue'
import { sessionState } from '../state/session'
import { requestConfirmation } from '../state/confirmation'
import { bootstrapResource, lineLabel, lineCanPlaceVoiceCall, loadBootstrap } from '../state/workspace'
import { isMessagingServiceReady, isVoiceServiceReady } from '../utils/operatorNetwork'
import { openDialer } from '../state/ui'
import { messageComposeRoute } from '../router/messageRoute'
import { getForwarderSettings } from '../api/client'
import { loadRecordingSettings, recordingSettingsState, updateDefaultRecording } from '../state/recording'

const route=useRoute(), router=useRouter()
const {locale}=useI18n()
const copy=computed(()=>firstRun(locale.value))
const step=computed(()=>Math.max(0,copy.value.steps.findIndex((_,i)=>String(i+1)===route.query.step)))
const owner=sessionState.userID
const admin=computed(()=>!!owner&&sessionState.userID===owner&&sessionState.role==='admin'&&sessionState.status==='authenticated')
const selected=ref(''), number=ref(''), feedback=ref('')
const busy=ref(false), channels=ref<number>()
const lines=computed(()=>bootstrapResource.data?.lines.filter(line=>!line.module_only&&line.id)??[])
const options=computed(()=>lines.value.map(line=>({label:lineLabel(line),value:line.id})))
const line=computed(()=>lines.value.find(l=>l.id===selected.value))
const identity=computed(()=>JSON.stringify([line.value?.id,line.value?.iccid,line.value?.imsi,line.value?.device_imei]))
const ready=computed(()=>{
  const l=line.value
  if(!l||bootstrapResource.status!=='ready'||l.emergency_only||l.trust_notice?.enforced&&!l.trust_notice.outgoing_allowed)return false
  if(step.value===2)return isMessagingServiceReady(l)&&(l.capabilities?.message===true||l.capabilities?.messaging===true)
  return isVoiceServiceReady(l)&&lineCanPlaceVoiceCall(l)
})
const validNumber=computed(()=>/^\+?\d{3,15}$/.test(number.value))
const recording=computed(()=>recordingSettingsState.status==='ready'?recordingSettingsState.data:null)
let epoch=0
function valid(id:number){return id===epoch&&admin.value}
async function run(action:(id:number)=>Promise<void>){
  if(!admin.value||busy.value)return
  const id=++epoch
  busy.value=true
  feedback.value=''
  try{await action(id)}
  catch{if(valid(id))feedback.value=copy.value.unavailable}
  finally{if(valid(id))busy.value=false}
}
function refresh(){
  return run(async id=>{
    if(step.value===4){
      channels.value=undefined
      const result=await getForwarderSettings()
      if(valid(id))channels.value=result.settings.forwarders.filter(row=>row.enabled).length
    }else if(step.value===5){
      if(!await loadRecordingSettings(true))throw Error()
    }else if(step.value){
      const data=await loadBootstrap(true)
      if(!valid(id))return
      if(!data)throw Error()
      if(!line.value)selected.value=lines.value.find(l=>l.id===data.line_settings.default_line_id)?.id||lines.value[0]?.id||''
    }
  })
}
watch([step,admin],()=>{
  ++epoch
  busy.value=false
  number.value=''
  feedback.value=''
  if(admin.value)void refresh()
},{immediate:true,flush:'sync'})
watch(identity,()=>{number.value='';feedback.value=''})
onBeforeUnmount(()=>{++epoch})

function visit(section:'security'|'node-pairing'|'forwarding',title:string){
  void run(async id=>{
    const accepted=await requestConfirmation({title,message:copy.value.changes,confirmLabel:copy.value.confirm})
    if(accepted&&valid(id))await router.push({name:'settings',params:{section}})
  })
}
function testLine(){
  void run(async id=>{
    const l=line.value, key=identity.value, target=number.value, sms=step.value===2
    if(!l||!ready.value||!validNumber.value||(!sms&&step.value!==3))return
    const ok=await requestConfirmation({title:sms?copy.value.sms:copy.value.call,
      message:[lineLabel(l),target,copy.value.review].join(' · '),confirmLabel:copy.value.confirm})
    if(!ok||!valid(id))return
    const fresh=await loadBootstrap(true)
    if(!valid(id))return
    if(!fresh||identity.value!==key||number.value!==target||!ready.value)throw Error()
    if(sms)await router.push(messageComposeRoute({recipient:target,name:'',lineKey:l.id}))
    else openDialer(target,'',l.id)
  })
}
function checkMic(){
  void run(async id=>{
    let timer:ReturnType<typeof setTimeout>|undefined
    try{
      const check=navigator.mediaDevices.getUserMedia({audio:true,video:false}).then(stream=>{
        try{return stream.getAudioTracks().some(track=>track.readyState==='live')}
        finally{for(const track of stream.getTracks())track.stop()}
      })
      const ok=await Promise.race([check,new Promise<boolean>(resolve=>{timer=setTimeout(()=>resolve(false),15000)})])
      if(valid(id))feedback.value=ok?copy.value.micOK:copy.value.micFail
    }catch{if(valid(id))feedback.value=copy.value.micFail}
    finally{clearTimeout(timer)}
  })
}
function toggleRecording(){
  void run(async id=>{
    const current=recording.value
    if(!current||recordingSettingsState.saving)return
    const next=!current.default_enabled, revision=current.revision
    const ok=await requestConfirmation({title:next?copy.value.on:copy.value.off,message:copy.value.help[5],confirmLabel:copy.value.confirm})
    if(!ok||!valid(id))return
    if(recording.value?.revision!==revision||recording.value.default_enabled===next||!await updateDefaultRecording(next))throw Error()
    if(valid(id))feedback.value=copy.value.saved
  })
}
function go(index:number){
  if(index>=copy.value.steps.length||index<0)return router.replace('/settings')
  return router.replace({path:'/settings',query:{guide:'1',step:String(index+1)}})
}
</script>

<template>
  <section v-if="admin" class="guide">
    <div class="sheet">
      <header><h1>{{ guideTitle(locale) }}</h1><button type="button" @click="go(-1)">{{ copy.leave }}</button></header>
      <nav :aria-label="guideTitle(locale)">
        <button v-for="(label,index) in copy.steps" :key="index" type="button" :aria-current="step===index?'step':undefined" @click="go(index)">
          <b>{{ index+1 }}</b> {{ label }}
        </button>
      </nav>
      <article>
        <h2>{{ copy.steps[step] }}</h2>
        <p>{{ copy.help[step] }}</p>
        <template v-if="step===0">
          <strong>{{ sessionState.username }}</strong>
          <button :disabled="busy" @click="visit('security',copy.security)">{{ copy.security }}</button>
        </template>
        <template v-if="step>=1&&step<=3">
          <button v-if="step===1" :disabled="busy" @click="visit('node-pairing',copy.pair)">{{ copy.pair }}</button>
          <div v-if="options.length" class="field"><span>{{ copy.line }}</span>
            <SelectControl v-model="selected" :label="copy.line" :disabled="busy" :options="options" />
          </div>
          <span v-else-if="!busy">{{ copy.none }}</span>
          <template v-if="step>1">
            <strong>{{ ready?copy.ready:copy.blocked }}</strong>
            <button v-if="step===3" :disabled="busy" data-action="microphone" @click="checkMic">{{ copy.mic }}</button>
            <label class="field">{{ copy.number }}
              <input v-model.trim="number" type="tel" maxlength="16" autocomplete="off" dir="ltr" :disabled="busy||!ready" />
            </label>
            <button :disabled="busy||!ready||!validNumber" data-action="test" @click="testLine">{{ step===2?copy.sms:copy.call }}</button>
            <small>{{ copy.waiting }}</small>
          </template>
        </template>
        <template v-if="step===4">
          <strong v-if="channels!==undefined">{{ copy.channels }} · {{ channels }}</strong>
          <button :disabled="busy" @click="visit('forwarding',copy.forwarding)">{{ copy.forwarding }}</button>
        </template>
        <template v-if="step===5&&recording">
          <strong>{{ recording.default_enabled?copy.enabled:copy.disabled }}</strong>
          <button :disabled="busy||recordingSettingsState.saving" data-action="recording" @click="toggleRecording">{{ recording.default_enabled?copy.off:copy.on }}</button>
        </template>
        <span v-if="busy||feedback" role="status">{{ busy?copy.checking:feedback }}</span>
        <button v-if="step" :disabled="busy" @click="refresh">{{ copy.refresh }}</button>
        <small>{{ copy.back }}</small>
      </article>
      <footer>
        <button type="button" :disabled="!step" @click="go(step-1)">{{ copy.prev }}</button>
        <button type="button" class="next" @click="go(step+1)">{{ step===5?copy.done:copy.next }}</button>
      </footer>
    </div>
  </section>
</template>

<style scoped>
.guide{height:100%;overflow:auto;background:var(--background);padding:clamp(12px,4vw,42px);box-sizing:border-box}
.sheet{max-width:800px;margin:auto;display:grid;gap:20px}
header,footer{display:flex;flex-wrap:wrap;gap:10px;justify-content:space-between;align-items:center}
h1,h2,p{margin:0}
h1{font-size:1.35rem}h2{font-size:1.12rem}
p,small{color:var(--muted);line-height:1.6}
nav{display:grid;gap:8px;grid-template-columns:repeat(auto-fit,minmax(min(100%,110px),1fr))}
button,input{min-height:42px;padding:8px 12px;background:var(--surface);border:1px solid var(--border);border-radius:10px;font:inherit;color:inherit;overflow-wrap:anywhere}
button{cursor:pointer;font-size:.9rem}
button:disabled{cursor:default;opacity:.55}
button[aria-current],.next{background:var(--accent,#106e63);color:white}
nav b{display:block}
article{padding:clamp(16px,3vw,28px);background:var(--surface);display:flex;align-items:flex-start;gap:14px;flex-direction:column;border:1px solid var(--border);border-radius:18px;overflow-wrap:anywhere}
.field{display:grid;gap:6px;width:min(100%,340px);font-size:.9rem}
input{min-width:0}
</style>
