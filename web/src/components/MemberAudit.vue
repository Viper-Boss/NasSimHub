<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { API_ROOT, fixtureMode, get, writeJSON } from '../api/client'
import type { UserAccount } from '../api/types'
import { requestConfirmation } from '../state/confirmation'

const props=defineProps<{user:UserAccount;users:UserAccount[];dirty:boolean}>()
const emit=defineEmits<{revoked:[]}>()
const {locale}=useI18n()
const zh=computed(()=>locale.value.startsWith('zh'))
import { labels, auditCopy } from '../i18n/memberAudit'
const words = computed(() => auditCopy(zh.value))
type Summary={user_id:string; web:number;mobile:number;pending:boolean;last_seen?:number}
type Entry={actor:string;at:number;operation:string;status:number;client:string}
type Data={events:Entry[];sessions:Summary[]}
const url=API_ROOT+'/security/member-access'
const data=ref<Data>()
const busy=ref(false)
const error=ref(false)
const current=computed(()=>data.value?.sessions.find(row=>row.user_id===props.user.id))
const display=(at:number)=>new Date(at).toLocaleString(locale.value)
const account=(id:string)=>props.users.find(user=>user.id===id)?.username??(words.value.unknown)
async function load(){
  if(busy.value||fixtureMode)return
  busy.value=true;error.value=false
  try{data.value=await get(url) as Data}catch{error.value=true;data.value=undefined}
  finally{busy.value=false}
}
async function revoke(){
  if(busy.value||fixtureMode||props.dirty||props.user.role!=='member')return
  const id=props.user.id
  if(!await requestConfirmation({title:words.value.confirm}))return
  busy.value=true;error.value=false
  try{await writeJSON(url,'POST',{user_id:id,confirm:true},200); emit('revoked')}
  catch{error.value=true;return}
  finally{busy.value=false}
  await load()
}
</script>

<template>
  <details class="audit" @toggle="($event.target as HTMLDetailsElement).open && load()">
    <summary class="ui-disclosure-summary">{{words.title}}</summary>
    <p v-if="fixtureMode">{{words.demo}}</p>
    <p role="alert" v-if="error">{{words.error}}</p>
    <button v-if="!fixtureMode" type="button" class="secondary-button" :disabled="busy" @click="load">{{words.refresh}}</button>
    <template v-if="current">
      <p>{{words.current}} · Web {{current.web}} · {{words.paired}} {{current.mobile}}
        <template v-if="current.pending"> · {{words.pending}}</template>
      </p>
      <p v-if="current.last_seen">{{words.active}} · {{display(current.last_seen)}}</p>
      <button v-if="user.role==='member'&&(current.web||current.mobile||current.pending)" class="secondary-button" type="button" :disabled="busy||dirty" @click="revoke">{{words.revoke}}</button>
    </template>
    <h4 v-if="data">{{words.events}}</h4>
    <ol v-if="data">
      <li v-for="(entry,index) in data.events" :key="index" :class="{failed:entry.status>=400}">
        {{account(entry.actor)}} · {{labels[entry.operation]?.[zh?0:1]??'—'}} · {{entry.status}}<br>
        <small>{{display(entry.at)}} · {{entry.client}}</small>
      </li>
    </ol>
  </details>
</template>

<style scoped>
.audit{padding:1rem;border:1px solid var(--border);border-radius:.8rem;overflow-wrap:anywhere}
summary{cursor:pointer;font-weight:600;margin-block:.4rem}
ol{padding:0;list-style:none;max-height:20rem;overflow:auto}
li{padding:.6rem 0;border-top:1px solid var(--border)}
small{color:var(--muted-strong)}
.failed{color:var(--danger)}
</style>
