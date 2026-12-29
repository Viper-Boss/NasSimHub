<script setup lang="ts">
import {assistantWord,type AssistantKey} from '../i18n/assistant'
import {computed,onBeforeUnmount,ref,watch} from 'vue'
import {useI18n} from 'vue-i18n'
import {Languages} from '@lucide/vue'
import {assistant,languages,type AssistantState} from '../api/assistant'
import {sessionState} from '../state/session'
import {requestConfirmation} from '../state/confirmation'
import SelectControl from './SelectControl.vue'

const props=defineProps<{lineId:string;text:string;kind:'sms'|'voicemail'|'call';note?:string}>()
const {locale}=useI18n()
const say=(key:AssistantKey)=>assistantWord(locale.value,key)
const target=ref(say('en'))
const panel=ref(false),busy=ref(false),original=ref(false)
const source=ref(''),translation=ref(''),error=ref('')
const visible=computed(()=>!!props.lineId&&sessionState.allowedLineIDs.includes(props.lineId))
let task:AbortController|undefined
function reset(){
 task?.abort();task=undefined
 panel.value=busy.value=original.value=false
 translation.value=source.value=error.value=''
}
watch([()=>props.lineId,()=>props.text,()=>props.note,()=>sessionState.userID,visible],reset,{flush:'sync'})
watch(target,()=>{translation.value='';original.value=false})
onBeforeUnmount(reset)
async function run(){
 if(!visible.value||busy.value)return
 const ctl=new AbortController()
 task=ctl;busy.value=true;error.value=''
 try{
  const cfg=await assistant<AssistantState>('read',{},ctl.signal)
  if(ctl.signal.aborted)return
  if(!cfg.preferences.lines.includes(props.lineId)){
   error.value=say('enable_this_line_first');return
  }
  const fields={version:cfg.version,provider_version:cfg.provider_version,line:props.lineId}
  if(props.note&&!source.value){
   const result=await assistant<{text:string}>('transcribe',{...fields,note:props.note},ctl.signal)
   if(!ctl.signal.aborted){source.value=result.text;original.value=true}
   return
  }
  if(!cfg.provider_version||!cfg.local&&!cfg.preferences.external){
   error.value=say('configure_or_authorize_translation');return
  }
  if(!cfg.local&&!await requestConfirmation({
    title:say('send_to_an_external_translator'),
    message:cfg.service.base+' · '+say('filtered_text_may_contain_names_provider_rete')
  }))return
  if(ctl.signal.aborted)return
  const result=await assistant<{text:string}>('translate',{...fields,kind:props.kind,text:source.value||props.text,target:target.value,confirm:!cfg.local},ctl.signal)
  if(!ctl.signal.aborted){translation.value=result.text;original.value=false}
 }catch(e){
  if(!ctl.signal.aborted){
   const status=(e as {status?:number}).status
   error.value=status===400?say('sensitive_or_oversized_text_blocked'):status===429?say('usage_limit_reached'):say('check_service_and_line_permission')
  }
 }finally{if(task===ctl)busy.value=false}
}
</script>
<template>
 <div v-if="visible" class="ai-tr" @click.stop>
  <button type="button" :aria-expanded="panel" @click="panel?reset():panel=true"><Languages :size="14"/>{{note?say('transcribe_and_translate'):say('translate')}}</button>
  <template v-if="panel">
   <div class="actions">
    <SelectControl v-if="!note||source" v-model="target" :options="languages" :disabled="busy" :label="say('target_language')"/>
    <button type="button" :disabled="busy" @click="run">{{busy?'…':note&&!source?say('transcribe_locally'):say('translate_now')}}</button>
    <button v-if="translation" type="button" @click="original=!original">{{original?say('translation'):say('original')}}</button>
   </div>
   <p v-if="translation||source" dir="auto">{{original?(source||text):translation}}</p>
   <p v-if="error" role="status">{{error}} · <RouterLink to="/assistant">{{say('settings')}}</RouterLink></p>
  </template>
 </div>
</template>
<style scoped>
.ai-tr{font-size:13px;line-height:1.6;margin-block:5px}
.actions,.ai-tr button{display:flex;align-items:center;gap:6px;flex-wrap:wrap}
.actions{margin-top:6px}
.ai-tr button{background:transparent;border:0;color:inherit;font-weight:600;padding:4px;cursor:pointer}
.ai-tr p{white-space:pre-wrap;overflow-wrap:anywhere;margin:6px 0;padding:6px;border-inline-start:2px solid currentColor}
.ai-tr a{color:inherit;text-decoration:underline}
</style>
