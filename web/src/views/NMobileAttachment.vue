<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Paperclip, Mic, Square, Download, X } from '@lucide/vue'
import { get, type NKNChatMessage } from '../api/client'
import { allowedPreview, attachmentCopy, downloadName, fileLimit, type LocalAttachment } from './nmobileMedia'

const props=defineProps<{ file?:NKNChatMessage['file']; disabled?:boolean; pending?:LocalAttachment }>()
const emit=defineEmits<{ select:[value?:LocalAttachment]; preparing:[value:boolean] }>()
const {locale}=useI18n()
const copy=computed(()=>attachmentCopy(locale.value))
const picker=ref<HTMLInputElement>()
const busy=ref(false), seconds=ref(0), recording=ref(false), warning=ref(''), url=ref(''), ownVoice=ref('')
let recorder:MediaRecorder|undefined
let stream:MediaStream|undefined
let interval:number|undefined
let expired=false
function release(){
  window.clearInterval(interval)
  stream?.getTracks().forEach(track=>track.stop())
  stream=undefined
}
function forget(){
  if(url.value)URL.revokeObjectURL(url.value)
  if(ownVoice.value)URL.revokeObjectURL(ownVoice.value)
  url.value=ownVoice.value=''
}
watch(()=>busy.value||recording.value,value=>{if(!props.file)emit('preparing',value)},{flush:'sync'})
watch(()=>props.pending,v=>{if(!v)forget()})
onBeforeUnmount(()=>{
  expired=true
  if(recorder?.state==='recording')recorder.stop()
  release()
  forget()
})
async function choose(blob:Blob,name:string,voice=false){
  if(expired || props.disabled)return
  warning.value=''
  if(!blob.size||blob.size>fileLimit||!name.trim()||new TextEncoder().encode(name).length>120||/[\\/:]/.test(name)){
    warning.value=copy.value.bad
    return
  }
  busy.value=true
  try{
    const bytes=new Uint8Array(await blob.arrayBuffer())
    if(expired || props.disabled)return
    let text=''
    for(let i=0;i<bytes.length;i+=8192)text+=String.fromCharCode(...bytes.subarray(i,i+8192))
    if(voice)ownVoice.value=URL.createObjectURL(blob)
    emit('select',{name,data:btoa(text)})
  }catch{warning.value=copy.value.failed}
  finally{busy.value=false}
}
function pick(){
  const f=picker.value?.files?.[0]
  if(f)void choose(f,f.name)
  if(picker.value)picker.value.value=''
}
async function record(){
  if(recording.value){
    if(recorder?.state==='recording')recorder.stop()
    return
  }
  if(busy.value||props.disabled)return
  busy.value=true
  warning.value=''
  try{
    const codec=['audio/webm;codecs=opus','audio/ogg;codecs=opus','audio/mp4'].find(s=>MediaRecorder.isTypeSupported(s))
    if(!codec || !navigator.mediaDevices)throw Error()
    stream=await navigator.mediaDevices.getUserMedia({audio:true})
    if(expired||props.disabled){release();return}
    const chunks:Blob[]=[]
    recorder=new MediaRecorder(stream,{mimeType:codec,audioBitsPerSecond:24000})
    let size=0
    recorder.ondataavailable=e=>{
      size+=e.data.size
      if(size<=fileLimit)chunks.push(e.data)
      else if(recorder?.state==='recording')recorder.stop()
    }
    recorder.onerror=()=>{warning.value=copy.value.mic;release();recording.value=false}
    recorder.onstop=()=>{
      release()
      recording.value=false
      if(size>fileLimit){warning.value=copy.value.bad;return}
      if(!expired&&!warning.value)void choose(new Blob(chunks,{type:codec}), 'voice.'+(codec.includes('ogg')?'ogg':codec.includes('mp4')?'m4a':'webm'),true)
    }
    recorder.start(500)
    recording.value=true
    seconds.value=0
    interval=window.setInterval(()=>{if(++seconds.value>=30&&recorder?.state==='recording')recorder.stop()},1000)
  }catch{warning.value=copy.value.mic;release()}
  finally{busy.value=false}
}
async function fetchBody(download=false){
  const file=props.file
  if(!file || busy.value || !/^[0-9a-f]{32}$/.test(file.ref))return
  warning.value=''
  busy.value=true
  try{
    if(!url.value){
      const result=await get('/api/v1/nkn/chat/messages?attachment='+file.ref) as {data:string}
      if(expired)return
      const bytes=Uint8Array.from(atob(result.data),c=>c.charCodeAt(0))
      if(!bytes.length||bytes.length>fileLimit||bytes.length!==file.size)throw Error()
      url.value=URL.createObjectURL(new Blob([bytes],{type:allowedPreview(file.mime)?file.mime:'application/octet-stream'}))
    }
    if(download){
      const a=document.createElement('a')
      a.download=downloadName(file.name,file.mime)
      a.href=url.value
      a.click()
    }
  }catch{warning.value=copy.value.failed}
  finally{busy.value=false}
}
</script>
<template>
  <div class="attachment">
    <template v-if="file">
      <span>{{file.name}}</span>
      <button v-if="allowedPreview(file.mime)" type="button" :disabled="busy" @click="url?forget():fetchBody()">
        {{url?copy.hide:file.mime.startsWith('audio/')?copy.listen:copy.view}}
      </button>
      <button type="button" :disabled="busy" @click="fetchBody(true)"><Download :size="15"/>{{copy.download}} · {{Math.ceil(file.size/1024)}} KiB</button>
      <img v-if="url&&allowedPreview(file.mime)&&file.mime.startsWith('image/')" :src="url" :alt="file.name"/>
      <audio v-if="url&&allowedPreview(file.mime)&&file.mime.startsWith('audio/')" controls :src="url" preload="none"/>
    </template>
    <template v-else-if="pending">
      <span>{{pending.name}}</span>
      <audio v-if="ownVoice" controls :src="ownVoice"/>
      <button type="button" :disabled="disabled" @click="emit('select')"><X :size="15"/>{{copy.discard}}</button>
    </template>
    <template v-else>
      <input ref="picker" hidden type="file" @change="pick"/>
      <button type="button" :disabled="busy||disabled||recording" @click="picker?.click()"><Paperclip :size="14"/>{{copy.choose}}</button>
      <button type="button" :disabled="busy||(!recording&&disabled)" @click="record">
        <Square v-if="recording" :size="14"/><Mic v-else :size="14"/>{{recording?copy.stop+' '+seconds+'s':copy.record}}
      </button>
      <small>{{copy.limit}}</small>
    </template>
    <small v-if="warning" role="alert">{{warning}}</small>
  </div>
</template>
<style scoped>
.attachment{display:flex;gap:6px 12px;align-items:center;flex-wrap:wrap;max-width:100%;font-size:12px;overflow-wrap:anywhere}
.attachment button{background:transparent;border:0;display:inline-flex;align-items:center;gap:4px;color:var(--accent);padding:4px 0;cursor:pointer}
.attachment button:disabled{opacity:.55;cursor:default}
.attachment img,.attachment audio{width:min(260px,100%);max-height:240px;object-fit:contain;border-radius:10px}
.attachment small{color:var(--muted)}
.attachment [role="alert"]{color:var(--danger)}
</style>
