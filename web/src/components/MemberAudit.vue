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
const labels:Record<string,[string,string]>={
  login:['登录','Login'], member_update:['成员权限或资料','Account or permissions'],session_revoke:['撤销会话','Session revocation'],
  password_change:['修改密码','Password change'], management:['管理操作','Management'], sms:['短信操作','SMS'],
  recording:['录音操作','Recording'],recording_read:['下载录音','Recording access'],call:['通话操作','Call']
}
type Summary={user_id:string; web:number;mobile:number;pending:boolean;last_seen?:number}
type Entry={actor:string;at:number;operation:string;status:number;client:string}
type Data={events:Entry[];sessions:Summary[]}
const url=API_ROOT+'/security/member-access'
const data=ref<Data>()
const busy=ref(false)
const error=ref(false)
const current=computed(()=>data.value?.sessions.find(row=>row.user_id===props.user.id))
const display=(at:number)=>new Date(at).toLocaleString(locale.value)
const account=(id:string)=>props.users.find(user=>user.id===id)?.username??(zh.value?'未知账号':'Unknown account')
async function load(){
  if(busy.value||fixtureMode)return
  busy.value=true;error.value=false
  try{data.value=await get(url) as Data}catch{error.value=true;data.value=undefined}
  finally{busy.value=false}
}
async function revoke(){
  if(busy.value||fixtureMode||props.dirty||props.user.role!=='member')return
  const id=props.user.id
  if(!await requestConfirmation({title:zh.value?'退出此成员的所有网页会话并撤销移动端配对？':'Sign this member out everywhere and revoke mobile pairing?'}))return
  busy.value=true;error.value=false
  try{await writeJSON(url,'POST',{user_id:id,confirm:true},200); emit('revoked')}
  catch{error.value=true;return}
  finally{busy.value=false}
  await load()
}
</script>

<template>
  <details class="audit" @toggle="($event.target as HTMLDetailsElement).open && load()">
    <summary>{{zh?'活跃会话与安全审计':'Active sessions & audit'}}</summary>
    <p v-if="fixtureMode">{{zh?'演示模式不读取或撤销真实会话。':'Sessions are unavailable in demo mode.'}}</p>
    <p role="alert" v-if="error">{{zh?'操作未确认，请重新读取。':'Could not confirm the result. Refresh to check.'}}</p>
    <button v-if="!fixtureMode" type="button" class="secondary-button" :disabled="busy" @click="load">{{zh?'刷新':'Refresh'}}</button>
    <template v-if="current">
      <p>{{zh?'当前账号':'Selected account'}} · Web {{current.web}} · {{zh?'已配对':'Paired'}} {{current.mobile}}
        <template v-if="current.pending"> · {{zh?'待配对':'Pairing pending'}}</template>
      </p>
      <p v-if="current.last_seen">{{zh?'网页最近活动':'Last web activity'}} · {{display(current.last_seen)}}</p>
      <button v-if="user.role==='member'&&(current.web||current.mobile||current.pending)" class="secondary-button" type="button" :disabled="busy||dirty" @click="revoke">{{zh?'撤销此成员的全部会话和配对':'Revoke all sessions & pairings for this member'}}</button>
    </template>
    <h4 v-if="data">{{zh?'全网关操作记录（最近 100 条）':'Gateway activity (latest 100)'}}</h4>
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
