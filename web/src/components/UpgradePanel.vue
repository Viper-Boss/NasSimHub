<script setup lang="ts">
import { hubVersion } from '../firmwareVersion'
import { hubWord } from '../i18n/hubTools'
import {computed,onMounted,onUnmounted,ref,watch} from 'vue'
import { useRoute } from 'vue-router'
import {PackageCheck,RefreshCw,ShieldCheck,ExternalLink} from '@lucide/vue'
import {fixtureMode,writeJSON} from '../api/client'
import {hubBase} from '../api/hubExtras'
import {requestConfirmation} from '../state/confirmation'
import SelectControl from './SelectControl.vue'
import SoftwareUpdateCard from './SoftwareUpdateCard.vue'
import {autoUpdateState} from '../state/autoUpdate'
import AutoUpdateCard from './AutoUpdateCard.vue'
import UpgradeHistory from './UpgradeHistory.vue'
const historyRevision=ref(0)
const route = useRoute()
const notice = computed(() => {
  const id = route.query.notice
  return typeof id === 'string' && id.length <= 256 ? id : undefined
})
import './hubPanels.css'
type Item={tag:string;preview:boolean;artifact:string;url:string;packaged:boolean}
type State={arch:string;current:string;trusted:boolean;worker:boolean;native:boolean;managed:boolean;pending:boolean;newer?:boolean;release?:Item|null;job:{status?:string;tag?:string}}
const status=ref<State>(),channel=ref('stable'),loading=ref(''),error=ref(''),checked=ref(false)
const ready=computed(()=>status.value?.native&&status.value.trusted&&status.value.worker&&status.value.newer&&status.value.release?.packaged&&!status.value.pending&&!fixtureMode)
const names:Record<string,string>={checking:hubWord('k134'),switching:hubWord('k135'),success:hubWord('k136'),rollback:hubWord('k137'),failed:hubWord('k138'),rollback_failed:hubWord('k139')}
let poll=0,closed=false,tries=0
function reset(){checked.value=false;error.value='';if(status.value){status.value.newer=false;status.value.release=undefined}}
async function run(action:'check'|'status'|'install'){
 if(loading.value)return
 const tag=status.value?.release?.tag??''
 const approvedChannel=channel.value
 if(action==='install'){
   if(!ready.value||autoUpdateState.installing||!await requestConfirmation({title:hubWord('k140')+hubVersion(tag)+hubWord('k141')}))return
   if(closed||loading.value||!ready.value||autoUpdateState.installing||tag!==status.value?.release?.tag||approvedChannel!==channel.value)return
 }
 error.value='';loading.value=action
 try{
   if(fixtureMode)status.value={arch:'arm64',current:hubWord('k142'),native:true,managed:false,worker:false,trusted:false,pending:false,job:{}}
   else status.value=await writeJSON(hubBase+'/upgrade','POST',{action,channel:approvedChannel,tag},200,undefined,action==='install'?180000:18000) as State
   checked.value=action==='check'
   if(action==='install')tries=0
 }catch{
   checked.value=false
   error.value=action==='check'?hubWord('k143'):action==='install'?hubWord('k144'):hubWord('k145')
 }finally{
   if(action==='install')historyRevision.value++
   loading.value='';clearTimeout(poll)
   if(!closed&&status.value?.pending&&tries++<90)poll=window.setTimeout(()=>run('status'),4000)
 }
}
watch(()=>autoUpdateState.result, result=>{if(result){historyRevision.value++;void run('status')}})
onMounted(()=>run('status'))
onUnmounted(()=>{closed=true;clearTimeout(poll)})
</script>
<template>
 <div class="hub-tools">
 <section class="hub-card hub-banner">
  <div class="hub-row hub-between"><h2 class="hub-row"><PackageCheck :size="22"/> {{hubWord('k162')}}</h2><button class="hub-btn" :disabled="!!loading" @click="run('status')"><RefreshCw :size="15"/>{{hubWord('k7')}}</button></div>
  <div v-if="status" class="hub-grid">
   <div class="hub-stat"><small>{{hubWord('k163')}}</small><strong>{{hubVersion(status.current)}}</strong></div>
   <div class="hub-stat"><small>{{hubWord('k164')}}</small><strong>{{status.arch.toUpperCase()}}</strong></div>
   <div class="hub-stat"><small>{{hubWord('k165')}}</small><strong>{{status.native?hubWord('k146'):status.managed?hubWord('k147'):hubWord('k148')}}</strong></div>
   <div v-if="status.native" class="hub-stat"><small>{{hubWord('k166')}}</small><strong>{{status.worker?hubWord('k149'):hubWord('k150')}}</strong></div>
  </div>
  <p v-if="error" role="alert" class="hub-warn">{{error}}</p>
  <p v-if="status?.pending||status?.job.status" class="hub-tip">{{status.pending?hubWord('k151'):names[status.job.status??'']||hubWord('k152')}} {{hubVersion(status.job.tag)}}</p>
 </section>
 <AutoUpdateCard/>
 <SoftwareUpdateCard v-if="status?.managed"/>
 <UpgradeHistory :revision="historyRevision" :notice="notice"/>
 <div class="hub-split">
  <details class="hub-card">
   <summary class="ui-disclosure-summary">{{hubWord('k167')}}</summary>
   <SelectControl v-model="channel" :disabled="!!loading" :label="hubWord('k161')" :options="[{value:'stable',label:hubWord('k153')},{value:'beta',label:hubWord('k154')}]" @update:model-value="reset"/>
   <div class="hub-row"><button class="hub-btn hub-cta" :disabled="!!loading||fixtureMode||status?.pending" @click="run('check')">{{loading==='check'?hubWord('k76'):hubWord('k155')}}</button><a class="hub-btn" href="https://github.com/Viper-Boss/NasSimHub/releases" target="_blank" rel="noopener noreferrer">{{hubWord('k168')}}<ExternalLink :size="14"/></a></div>
   <p v-if="fixtureMode">{{hubWord('k169')}}</p>
   <template v-if="checked">
    <div class="hub-tip" v-if="status?.release">
     <b>{{hubVersion(status.release.tag)}} · {{status.newer?hubWord('k156'):hubWord('k157')}}</b>
     <p>{{status.release.packaged?status.release.artifact:hubWord('k158')}}</p>
     <a :href="status.release.url" target="_blank" rel="noopener noreferrer" class="hub-btn">{{hubWord('k170')}}</a>
    </div>
    <p v-else class="hub-tip">{{hubWord('k171')}}</p>
   </template>
   <button class="hub-btn" :disabled="!ready||!!loading||autoUpdateState.installing" @click="run('install')">{{loading==='install'?hubWord('k159'):hubWord('k160')}}</button>
  </details>
  <div class="hub-card">
   <h3 class="hub-row"><ShieldCheck :size="18"/> {{hubWord('k172')}}</h3>
   <p class="hub-warn" v-if="!status?.native">{{hubWord('k173')}}</p>
   <p class="hub-warn" v-else-if="!status.trusted">{{hubWord('k174')}}</p>
   <p class="hub-warn" v-else-if="!status.worker">{{hubWord('k175')}}</p>
   <p v-else>{{hubWord('k176')}}</p>
   <p>{{hubWord('k177')}}</p>
   <div class="hub-row"><RouterLink class="hub-btn" to="/center/backup">{{hubWord('k178')}}</RouterLink><RouterLink class="hub-btn" to="/center/health">{{hubWord('k179')}}</RouterLink></div>
  </div>
 </div>
 </div>
</template>
