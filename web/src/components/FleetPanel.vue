<script setup lang="ts">
import { hubVersion } from '../firmwareVersion'
import { hubWord } from '../i18n/hubTools'
import {computed,onMounted,onUnmounted,ref} from 'vue'
import {useRoute} from 'vue-router'
import {Network,RefreshCw,Plus,Copy,ChevronRight,Phone} from '@lucide/vue'
import {fixtureMode,writeJSON} from '../api/client'
import {hubBase} from '../api/hubExtras'
import {bootstrapResource,lineLabel} from '../state/workspace'
import {requestConfirmation} from '../state/confirmation'
import {openDialer} from '../state/ui'
import './hubPanels.css'
type Text={name:string;phone:string;text?:string;at?:string}
type Line={id:string;label:string;state:string;dial:boolean;signal:number|null}
type Snapshot={version:string;lines:Line[];active:boolean;messages:Text[]|null;contacts:Text[]|null}
type Peer={id:string;name:string;url:string;snapshot:Snapshot|null}
type Book={enabled:boolean;messages:boolean;contacts:boolean;peers:Peer[]}
const fleet=ref<Book>({enabled:false,messages:false,contacts:false,peers:[]})
const origin=window.location.origin
const route=useRoute()
const localLines=computed(()=>bootstrapResource.data?.lines??[])
const requested=computed(()=>localLines.value.find(l=>l.id===route.query.line))
const empty=()=>({name:'',url:'',token:'',ca:''})
const form=ref(empty()),busy=ref(false),error=ref(''),key=ref(''),shareMessages=ref(false),shareContacts=ref(false)
const selected=ref<Peer>(),query=ref(''),copied=ref(false)
const online=computed(()=>fleet.value.peers.filter(p=>p.snapshot).length)
const contacts=computed(()=>(selected.value?.snapshot?.contacts??[]).filter(c=>(c.name+c.phone).includes(query.value.trim())))
const directory=ref<Peer[]>()
const directoryRows=computed(()=>{
 const rows=new Map<string,{name:string;phone:string;sources:Set<string>}>()
 const search=query.value.trim().toLocaleLowerCase().replace(/\s/g,'')
 for(const p of directory.value??[])for(const c of p.snapshot?.contacts??[]){
  const number=c.phone.replace(/[\s()-]/g,'')
  const source=p.id==='local'?hubWord('localSource'):p.name
  if(!number||!(c.name+number+source).toLocaleLowerCase().replace(/\s/g,'').includes(search))continue
  const row=rows.get(number)??{name:c.name,phone:c.phone,sources:new Set<string>()}
  if(!row.name)row.name=c.name
  row.sources.add(source)
  rows.set(number,row)
 }
 return Array.from(rows.values())
})
let timer=0,secretTimer=0,closed=false
function close(){directory.value=undefined;selected.value=undefined;query.value='';clearTimeout(timer)}
function target(p:Peer,line:Line){return p.url+'/center/fleet?line='+encodeURIComponent(line.id)}
async function request(body:Record<string,unknown>){
  if(fixtureMode)return {enabled:false,messages:false,contacts:false,peers:[]}
  return await writeJSON(hubBase+'/fleet','POST',body,200,undefined,12000)
}
async function act(action:string,id=''){
 if(busy.value)return
 const question=action==='issue'?hubWord('k0'):action==='revoke'?hubWord('k1'):action==='remove'?hubWord('k2'):''
 if(question&&!await requestConfirmation({title:question}))return
 if(busy.value||closed)return
 busy.value=true;error.value='';copied.value=false
 try{
  if(action==='directory'){
   close()
   const list=(await request({action}) as Book).peers
   if(!closed){directory.value=list;timer=window.setTimeout(close,120000)}
   return
  }
  if(action==='read'){
   close()
   const peer=(await request({action,id}) as Book).peers[0]
   if(!peer?.snapshot)throw new Error()
   if(!closed){selected.value=peer;timer=window.setTimeout(close,120000)}
   return
  }
  if(action!=='list'){
   if(fixtureMode)return
   const result=await request({action,id,...(action==='add'?{peer:{...form.value}}:{}),...(action==='issue'?{messages:shareMessages.value,contacts:shareContacts.value}:{})}) as {key:string}
   if(action==='issue'||action==='revoke'){
      key.value=result.key
      window.clearTimeout(secretTimer)
      secretTimer=window.setTimeout(()=>{key.value=''},90000)
   }
   if(action==='add')form.value=empty()
   close()
  }
  const next=await request({action:'list'}) as Book
  fleet.value=next;shareMessages.value=next.messages;shareContacts.value=next.contacts
 }catch{error.value=action==='add'?hubWord('k3'):hubWord('k4');if(action==='list')fleet.value.peers=[]}
 finally{busy.value=false}
}
async function copy(){try{await navigator.clipboard.writeText(key.value);copied.value=true}catch{error.value=hubWord('k5')}}
onMounted(()=>act('list'))
onUnmounted(()=>{closed=true;close();clearTimeout(secretTimer);key.value='';form.value=empty()})
</script>
<template>
<div class="hub-tools">
 <div class="hub-card hub-banner">
  <div class="hub-row hub-between"><h2 class="hub-row"><Network :size="21"/> {{hubWord('k25')}}</h2><button class="hub-btn" @click="act('list');close()" :disabled="busy"><RefreshCw :size="15"/>{{busy?hubWord('k6'):hubWord('k7')}}</button></div>
  <div class="hub-grid">
   <div class="hub-stat"><small>{{hubWord('k26')}}</small><strong>{{localLines.length}}</strong></div>
   <div class="hub-stat"><small>{{hubWord('k27')}}</small><strong>{{online}} / {{fleet.peers.length}}</strong></div>
   <div class="hub-stat"><small>{{hubWord('k28')}}</small><strong>{{fleet.peers.reduce((n,p)=>n+(p.snapshot?.lines.length??0),0)}}</strong></div>
   <div class="hub-stat"><small>{{hubWord('k29')}}</small><strong>{{fleet.enabled?hubWord('k8'):hubWord('k9')}}</strong></div>
  </div>
  <p>{{hubWord('k30')}}</p>
  <p class="hub-warn" v-if="fixtureMode">{{hubWord('k31')}}</p>
  <p role="alert" v-if="error" class="hub-warn">{{error}}</p>
 </div>
 <section class="hub-card">
  <div class="hub-row hub-between"><h3>{{hubWord('k32')}} {{origin}}</h3><div class="hub-row"><button class="hub-btn" :disabled="busy||fixtureMode" @click="act('directory')">{{hubWord('directory')}}</button><RouterLink to="/devices" class="hub-btn">{{hubWord('k33')}}</RouterLink></div></div>
  <p v-if="route.query.line&&!requested" class="hub-warn">{{hubWord('k34')}}</p>
  <div v-for="line in localLines" :key="line.id" class="hub-row hub-between hub-rule" :class="{'hub-tip':requested?.id===line.id}">
   <b>{{lineLabel(line)}}</b><button class="hub-btn" :disabled="!line.capabilities?.dial" @click="openDialer('', '',line.id)"><Phone :size="14"/>{{hubWord('k35')}}</button>
  </div>
  <div v-for="p in fleet.peers" :key="p.id" class="hub-rule">
   <div class="hub-row hub-between"><div><b>{{p.name}}</b> · <span :class="p.snapshot?'hub-good':'hub-warn'">{{p.snapshot?p.snapshot.active?hubWord('k10'):hubWord('k11'):hubWord('k12')}}</span><p>{{p.url}} · {{hubVersion(p.snapshot?.version)||hubWord('k13')}}</p></div>
    <div class="hub-row">
     <button class="hub-btn" :disabled="!p.snapshot||busy" @click="act('read',p.id)">{{hubWord('k36')}}</button>
     <a class="hub-btn" :href="p.url+'/center/operations'" target="_blank" rel="noreferrer noopener">{{hubWord('k37')}} <ChevronRight :size="14"/></a>
     <button class="hub-btn" :disabled="busy" @click="act('remove',p.id)">{{hubWord('k38')}}</button>
    </div>
   </div>
   <div class="hub-row" v-for="(l,i) in p.snapshot?.lines" :key="l.id">
    <small>{{l.label||(hubWord('k14')+(i+1))}} · {{l.signal==null?hubWord('k15'):l.signal+'%'}}</small>
    <a v-if="l.dial" class="hub-btn" :href="target(p,l)" target="_blank" rel="noopener noreferrer">{{hubWord('k39')}}</a>
   </div>
  </div>
  <p v-if="!fleet.peers.length">{{hubWord('k40')}}</p>
 </section>
 <section v-if="directory" class="hub-card">
   <div class="hub-row hub-between"><h3>{{hubWord('directory')}} · {{directoryRows.length}}</h3><button class="hub-btn" @click="close">{{hubWord('k42')}}</button></div>
   <p>{{hubWord('scope')}} {{hubWord('k43')}}</p>
   <p v-if="directory.some(p=>!p.snapshot?.contacts)" class="hub-warn">{{hubWord('missingBooks')}}</p>
   <label>{{hubWord('searchPeople')}}<input v-model="query" autocomplete="off" :placeholder="hubWord('k23')"/></label>
   <div class="hub-list">
    <div v-for="row in directoryRows" :key="row.phone" class="hub-row hub-between hub-rule">
     <div><b>{{row.name||row.phone}}</b><p>{{Array.from(row.sources).join(' · ')}}</p></div>
     <span>{{row.phone}}</span><button class="hub-btn" @click="openDialer(row.phone,row.name)">{{hubWord('k46')}}</button>
    </div>
    <p v-if="!directoryRows.length">{{hubWord('k16')}}</p>
   </div>
 </section>
 <section v-if="selected?.snapshot" class="hub-card">
  <div class="hub-row hub-between"><h3>{{selected.name}} {{hubWord('k41')}}</h3><button class="hub-btn" @click="close">{{hubWord('k42')}}</button></div>
  <p>{{hubWord('k43')}}</p>
  <div class="hub-split">
   <div><h3>{{hubWord('k44')}}</h3><p v-if="!selected.snapshot.messages?.length">{{selected.snapshot.messages?hubWord('k16'):hubWord('k17')}}</p>
    <div class="hub-list"><div v-for="(m,i) in selected.snapshot.messages" :key="i" class="hub-rule"><b>{{m.name||m.phone}}</b><small v-if="m.at"> · {{new Date(m.at).toLocaleString()}}</small><p>{{m.text}}</p></div></div>
   </div>
   <div><h3>{{hubWord('k45')}}</h3><p v-if="!selected.snapshot.contacts?.length">{{selected.snapshot.contacts?hubWord('k18'):hubWord('k17')}}</p>
   <input v-else v-model="query" :placeholder="hubWord('k23')"/>
   <div class="hub-list"><div class="hub-row hub-between hub-rule" v-for="(c,i) in contacts" :key="i"><b>{{c.name}}</b><span>{{c.phone}}</span><button class="hub-btn" @click="openDialer(c.phone,c.name)">{{hubWord('k46')}}</button></div></div>
   </div>
  </div>
 </section>
 <div class="hub-split">
 <form class="hub-card" @submit.prevent="act('add')" autocomplete="off">
   <h3>{{hubWord('k47')}}</h3>
   <label>{{hubWord('k48')}}<input v-model.trim="form.name" required maxlength="32" :placeholder="hubWord('k24')"/></label>
   <label>{{hubWord('k49')}}<input v-model.trim="form.url" type="url" required pattern="https://.+" placeholder="https://nas.example.com:7577"/></label>
   <label>{{hubWord('k50')}}<input v-model.trim="form.token" type="password" autocomplete="new-password" required maxlength="128"/></label>
   <details><summary class="ui-disclosure-summary">{{hubWord('k51')}}</summary><label>{{hubWord('k52')}}<textarea v-model.trim="form.ca" rows="4" maxlength="16384" placeholder="-----BEGIN CERTIFICATE-----"/></label></details>
   <button class="hub-btn hub-cta" :disabled="busy||fixtureMode"><Plus :size="15"/>{{hubWord('k53')}}</button>
 </form>
 <div class="hub-card">
   <h3>{{hubWord('k54')}}</h3><p>{{hubWord('k55')}}</p>
   <label class="hub-row"><input class="ui-check" type="checkbox" v-model="shareMessages"/>{{hubWord('k56')}}</label>
   <label class="hub-row"><input class="ui-check" type="checkbox" v-model="shareContacts"/>{{hubWord('k57')}}</label>
   <p>{{hubWord('k58')}}</p>
   <div class="hub-row"><button class="hub-btn" :disabled="busy||fixtureMode" @click="act('issue')">{{fleet.enabled?hubWord('k19'):hubWord('k20')}}</button><button v-if="fleet.enabled" class="hub-btn" :disabled="busy||fixtureMode" @click="act('revoke')">{{hubWord('k59')}}</button></div>
   <template v-if="key"><output class="hub-copy">{{key}}</output><div class="hub-row"><button class="hub-btn" @click="copy"><Copy :size="14"/>{{copied?hubWord('k21'):hubWord('k22')}}</button><button class="hub-btn" @click="key=''">{{hubWord('k60')}}</button></div></template>
 </div>
 </div>
</div>
</template>
