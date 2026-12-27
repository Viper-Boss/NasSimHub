<script setup lang="ts">
import BatchPolicyPanel from './BatchPolicyPanel.vue'
import NodeStability from './NodeStability.vue'
import { stickVersion, packageLabel } from '../firmwareVersion'
import { automaticCatalogEnabled, setAutomaticCatalog, reserveCatalogCheck, probeMicrophone, type MicResult } from '../state/fleetCheck'
import {fleetWord} from '../i18n/fleetHealth'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { Radio, Activity, Smartphone, Phone, Send, MessagesSquare, ArrowUpRight, RefreshCw, Search, ShieldCheck } from '@lucide/vue'
import StandbyPlan from './StandbyPlan.vue'
import SelectControl from './SelectControl.vue'
import { issues } from '../i18n/fleetHealth'
import { ApiError, type LineSummary } from '../api/types'
import { fixtureMode, writeJSON, submitStickPackage, fetchStickRelease } from '../api/client'
import { useI18n } from 'vue-i18n'
import { usageWord } from '../i18n/usageAndSpace'
import { checkSpace, spaceSummary } from './updateSpace'
import { updateWord } from '../i18n/autoUpdate'
import { autoUpdateState, isWorking, progressOf, refreshUpdates, stickItems, useAutoUpdate } from '../state/autoUpdate'
import UpdateRing from './UpdateRing.vue'
import { requestConfirmation } from '../state/confirmation'
import { transportWords } from '../i18n/rustSimHubTransport'
import { upgradeHealthy, watchStickUpgrade } from '../state/stickUpgradeHealth'
import { lineDisplayLabel, lineDisplayNumber } from '../utils/lineIdentity'

type Route = { address: string; certificate: string }
type Paths = { usb?: Route; wifi?: Route; bluetooth?: string }
type Policy = { calls:boolean; sync_sms:boolean; send_sms:boolean; forward_sms:boolean }
type Metric = 'cpu'|'signal'|'temperature'|'memory'|'free'|'uptime'
type Point = Record<Metric,number|null> & {at:string}
type Diagnostics=import('../state/nodeStability').Stability & {alerts:string[];signal:number|null;voice:string;switches:number;restarts:number;pcm:number;pending:number;history:Point[]|null}
type Health = { app_storage_total_bytes?:number;app_storage_free_bytes?:number;data_storage_free_bytes?:number;access_technologies?:string[]; firmware_epoch:number; build_epoch:number; temperature_c:number|null; cpu_percent:number|null; memory_total_bytes:number; memory_available_bytes:number|null; uptime_seconds:number }
type Backup={revision:number;policy:Policy}
type Device = { update_authorized?:boolean; route_revisions?:number[];diagnostics?:Diagnostics;backups?:Backup[]; policy:Policy; resources:Health; operator:string; registered:boolean; in_call:boolean; last_seen:string; id: string; paths: Paths; transport: string; online: boolean; line_epoch: number }
const cachedSelection=ref<string[]>([])
const allowUpdate=ref(true)
const grantID=ref('')
const grantName=ref(''),grantPass=ref('')
type Response = { routes?: Route[]; devices?: Device[]; device?: Device }
const props = defineProps<{ lines?: LineSummary[] }>()
const { locale } = useI18n()
const words = computed(() => transportWords(locale.value))
const devices = ref<Device[]>([])
const candidates = ref<Route[]>([])
const zh=computed(()=>locale.value.startsWith('zh'))
const query=ref(''), filter=ref('all'), sort=ref('state'), compact=ref(false)
const metric=ref<Metric>('signal')
const stale=ref(false)
const showChecks=ref(false)
const microphone=ref<MicResult|'micWaiting'|''>('')
async function runChecks(){
  if(disposed || busy.value || upgrading.value || fixtureMode || microphone.value==='micWaiting')return
  microphone.value='micWaiting'
  // Invoke during the user's click, before any asynchronous NAS work.
  const probe=devices.value.some(d=>d.in_call) ? Promise.resolve('micPaused' as const) : probeMicrophone()
  void probe.then(result=>{if(!disposed)microphone.value=result})
  await run('list')
  if(!disposed)showChecks.value=!error.value && !stale.value
}
async function migrate(d:Device,source:string){
  const from=devices.value.find(item=>item.id===source)
  if(!from || from===d || stale.value || d.in_call || upgrading.value || busy.value)return
  const next={...from.policy}
  if(await requestConfirmation({title:fleetWord(locale.value,'copy')+' → '+(networkIP(d)||d.id)+' · '+policyLabel(next)})){
    if(!disposed && !stale.value && devices.value.find(item=>item.id===d.id)?.line_epoch===d.line_epoch)await run('policy',{id:d.id,policy:next})
  }
}
const reachable=(d:Device)=>d.diagnostics?.layers ? d.diagnostics.layers.management==='online' : d.online
const alerts=(d:Device)=>d.diagnostics?.alerts||(!d.online?['offline']:[])
const issueText=(d:Device)=>alerts(d).map(k=>issues[k]?.[zh.value?0:1]||'—').join(' · ')
const visible=computed(()=>devices.value.filter(d=>{
  const term = query.value.toLowerCase().trim()
  const digits = /^[+\d\s()-]+$/.test(term) ? term.replace(/\D/g, '') : ''
  const line = lineForDevice(d)
  const match = [deviceLabel(d), networkIP(d), d.id, d.operator, d.transport, installedVersion(d), stickVersion(installedVersion(d))]
    .join(' ').toLowerCase().includes(term) ||
    (digits !== '' && lineDisplayNumber(line).replace(/\D/g, '').includes(digits))
  return match && (filter.value==='all'||(filter.value==='online'?reachable(d):filter.value==='calls'?d.in_call:alerts(d).length>0))
}).sort((a,b)=>{
  if(sort.value==='temperature')return (b.resources?.temperature_c??-100)-(a.resources?.temperature_c??-100)
  if(sort.value==='ip')return (networkIP(a)||'').localeCompare(networkIP(b)||'',undefined,{numeric:true})
  return Number(b.in_call)-Number(a.in_call)||alerts(b).length-alerts(a).length
}))
const alertCount=computed(()=>devices.value.filter(d=>alerts(d).length).length)
const mib=(v?:number|null)=>typeof v==='number'&&Number.isFinite(v)&&v>=0?(v/1048576).toFixed(1)+' MiB':'—'
const metrics=computed(()=>({signal:fleetWord(locale.value,'signal'),cpu:'CPU',memory:words.value.memory,temperature:words.value.temperature,free:fleetWord(locale.value,'freeSpace'),uptime:words.value.uptime}))
function points(d:Device){
  const list=d.diagnostics?.history||[]
  const key=metric.value
  const scale=key==='free'||key==='uptime'?Math.max(1,...list.map(p=>p[key]??0)):100
  return list.map((p,index)=>{
    const v=p[key]
    const value=v==null?'—':key==='free'?mib(v):key==='uptime'?age(v):Math.round(v)+(key==='temperature'?' °C':'%')
    const reboot=p.uptime!=null && p.uptime>0 && p.uptime<(list[index-1]?.uptime??0)
    const label=new Date(p.at).toLocaleTimeString()+' · '+value+(reboot?' · '+words.value.rebootMark:'')
    return {at:p.at,label,reboot,height:v==null?0:Math.max(2,Math.min(100,v/scale*100))}
  })
}
async function restorePaths(device:Device,revision:number){
  if(await requestConfirmation({title:fleetWord(locale.value,'routeRestore')+' · '+(networkIP(device)||device.id),message:new Date(revision).toLocaleString()+' · '+fleetWord(locale.value,'routeInfo')})){
    if(!disposed && !upgrading.value && !busy.value)await run('restore_paths',{id:device.id,revision})
  }
}
function policyLabel(p:Policy){
  return options.value.filter(o=>p[o.key]).map(o=>o.name).join(' · ')||(fleetWord(locale.value,'allOff'))
}
async function restore(d:Device,b:Backup){
  if(await requestConfirmation({title:(fleetWord(locale.value,'restorePolicy'))+(networkIP(d)||d.id)+' · '+policyLabel(b.policy)}))
    await run('restore_policy',{id:d.id,revision:b.revision})
}

const selected = ref<string[]>([])
const ownerName=ref('')
const ownerPass=ref('')
const file=ref<File>()
const upgrading=ref(false)
const stopAfter=ref(false)
const processed=ref(0), batchSize=ref(0)
const noteNames=ref<Record<string,string>>({})
const notes=ref<Record<string,string>>({})
const eligible=computed(()=>devices.value.filter(d=>d.online && !d.in_call && networkIP(d)))
type ReleasePackage={key:string;tag:string;name:string;size:number;digest:string}
const catalog=ref<ReleasePackage[]>([])
const catalogStatus=ref('')
const catalogBusy=ref(false)
const packageInput=ref<HTMLInputElement>()
const catalogAbort=new AbortController()
const autoCatalog=ref(false)
const preferenceError=ref(false)
function automaticCheck(){
  if(disposed||fixtureMode||busy.value||upgrading.value||catalogBusy.value||!devices.value.length)return
  const state=reserveCatalogCheck()
  if(state==='ready')void checkReleases()
  if(state==='blocked')preferenceError.value=true
  if(state==='recent'&&!catalogStatus.value)catalogStatus.value=words.value.recentCatalog
}
function setAutoCheck(e:Event){
  const input=e.target as HTMLInputElement
  preferenceError.value=!setAutomaticCatalog(input.checked)
  if(preferenceError.value){input.checked=autoCatalog.value;return}
  autoCatalog.value=input.checked
  if(input.checked)automaticCheck()
}
onUnmounted(()=>catalogAbort.abort())
async function checkReleases(){
  if(fixtureMode||upgrading.value||catalogBusy.value||busy.value)return
  catalogBusy.value=true
  catalog.value=[]
  catalogStatus.value=words.value.checkingCatalog
  try {
    const result=await writeJSON(endpoint,'POST',{action:'release_list'},200,catalogAbort.signal,30000) as {packages:ReleasePackage[]}
    if(!Array.isArray(result.packages))throw Error()
    catalog.value=result.packages
    catalogStatus.value=result.packages.length?words.value.selectRelease:words.value.noRelease
  }catch{
    catalogStatus.value=words.value.catalogError
  }finally{catalogBusy.value=false}
}
async function chooseRelease(item:ReleasePackage){
  if(fixtureMode||upgrading.value||catalogBusy.value||busy.value||!catalog.value.includes(item))return
  catalogBusy.value=true
  catalogStatus.value=words.value.downloading
  file.value=undefined
  if(packageInput.value)packageInput.value.value=''
  try{
    const blob=await fetchStickRelease(item.key,catalogAbort.signal)
    if(blob.size!==item.size || blob.size<76 || blob.size>24*1024*1024+8192+76)throw Error()
    const digest=await crypto.subtle.digest('SHA-256',await blob.arrayBuffer())
    const hex=Array.from(new Uint8Array(digest),v=>v.toString(16).padStart(2,'0')).join('')
    if(disposed||'sha256:'+hex!==item.digest||await blob.slice(0,8).text()!=='RSHAPP01')throw Error()
    file.value=new File([blob],item.name,{type:'application/octet-stream'})
    catalogStatus.value=words.value.downloadReady
  }catch{
    catalogStatus.value=words.value.catalogError
  }finally{catalogBusy.value=false}
}
function chooseFile(e:Event){
  catalogStatus.value=''
  file.value=(e.target as HTMLInputElement).files?.[0]
}
useAutoUpdate()
const installedVersion=(d:Device)=>d.resources?.firmware_epoch || d.resources?.build_epoch || 0
const routeOf=(d:Device)=>d.transport==='usb' && d.paths.usb ? d.paths.usb : d.paths.wifi || d.paths.usb
const targetOf=(d:Device)=>({...routeOf(d),line_epoch:d.line_epoch,installed:installedVersion(d)})
type UpdateObservation={state?:string;epoch?:number;manifest_sha256?:string;request_id?:string;phase?:string}
const verification=ref<{key:string;message:string}>()
const verificationKey=(d:Device)=>JSON.stringify([d.id,d.line_epoch,routeOf(d)?.address,routeOf(d)?.certificate,d.resources?.firmware_epoch])
async function checkInstalled(d:Device){
  if(fixtureMode||disposed||busy.value||upgrading.value||stale.value||!d.update_authorized||!d.online||d.in_call||!routeOf(d))return
  busy.value=true
  revision++
  const key=verificationKey(d)
  verification.value={key,message:words.value.progress}
  try{
    const result=await send('update_receipt',{id:d.id,target:targetOf(d)}) as UpdateObservation
    const own=result.state==='received' && !!result.request_id
    const installed=result.state==='installed' && !result.request_id && !result.phase
    if(own && result.phase==='restored'){
      verification.value={key,message:words.value.rollbackDetected}
      return
    }
    if(!(installed || own && result.phase==='confirmed') || !Number.isSafeInteger(result.epoch) ||
        !result.epoch || result.epoch!==d.resources?.firmware_epoch || !/^[a-f0-9]{64}$/i.test(result.manifest_sha256??''))throw Error()
    verification.value={key,message:[stickVersion(result.epoch),installed?words.value.installedOnly:words.value.confirmedReceipt,
      'SHA-256 '+result.manifest_sha256!.slice(0,12)+'…'].join(' · ')}
  }catch{
    verification.value={key,message:words.value.unconfirmedReceipt}
  }finally{busy.value=false}
}
const grantDevice=computed(()=>devices.value.find(d=>d.id===grantID.value))
const manualLogin=computed(()=>eligible.value.some(d=>selected.value.includes(d.id)&&!d.update_authorized))
async function grant(){
 const d=grantDevice.value
 if(!d||busy.value||fixtureMode||upgrading.value||stale.value)return
 const input={id:d.id,target:targetOf(d),username:grantName.value.normalize('NFC'),password:grantPass.value.normalize('NFC')}
 grantPass.value=''
 await run(d.update_authorized?'revoke_update':'grant_update',input)
 input.password=''
 if(!error.value){grantID.value='';await run('list')}
}
const readyEpoch=computed(()=>Math.max(0,...stickItems.value.filter(i=>i.phase==='ready').map(i=>i.epoch??0)))
const outdated=computed(()=>eligible.value.filter(d=>{
  const board=autoUpdateState.status?.boards?.[d.id]
  const epoch=board?stickItems.value.find(i=>i.kind===board && i.phase==='ready')?.epoch:readyEpoch.value
  return installedVersion(d)>0 && installedVersion(d)<(epoch??0)
}))
const chosen=computed(()=>outdated.value.filter(d=>cachedSelection.value.includes(d.id)))
const cacheLogin=computed(()=>chosen.value.some(d=>!d.update_authorized))
type Preview={space?:unknown;epoch:number;manifest_sha256:string;state:string;verified:boolean;request_id?:string;board?:string}
// Cached and file uploads each have an explicit selection.
async function upgrade(cached=false){
  const pkg=file.value
  if(stale.value || busy.value || upgrading.value || fixtureMode || catalogBusy.value) return
  const targets=cached?[...chosen.value]:eligible.value.filter(d=>selected.value.includes(d.id))
  const approvedPackages=stickItems.value.filter(item=>item.phase==='ready').map(item=>({board:item.kind,epoch:item.epoch,tag:item.tag}))
  if(cached){
    if(!targets.length || targets.length!==cachedSelection.value.length || !await requestConfirmation({title:updateWord(locale.value,'updateAll')+' · '+targets.length,
      message:updateWord(locale.value,'sticksConfirm')+' '+targets.map(d=>networkIP(d)).join(' · ')+' / '+approvedPackages.map(p=>p.board+' '+stickVersion(p.epoch)).join(' · ')}))return
    if(disposed || stale.value || busy.value || upgrading.value || catalogBusy.value)return
  }else{
    if(!pkg)return
    if(!targets.length || targets.length!==selected.value.length){
      error.value=words.value.changedTarget
      return
    }
    if(!/\.rshapp$/i.test(pkg.name) || pkg.size<76 || pkg.size>24*1024*1024+8192+76){
      error.value=words.value.badPackage
      return
    }
  }
  upgrading.value=true
  verification.value=undefined
  stopAfter.value=false
  error.value=''
  notes.value={}
  processed.value=0
  batchSize.value=targets.length
  noteNames.value=Object.fromEntries(targets.map(d=>[d.id,networkIP(d)||'…'+d.id.slice(-8)]))
  const legacyAuth={username:ownerName.value.normalize('NFC'),password:ownerPass.value.normalize('NFC')}
  ownerPass.value=''
  const version=installedVersion
  const route=(d:Device)=>d.transport==='usb' && d.paths.usb ? d.paths.usb : d.paths.wifi || d.paths.usb
  let current='',failure=words.value.changedTarget
  try {
    for(const [index,target] of targets.entries()){
      if(disposed || stopAfter.value) break
      const id=target.id
      const auth=target.update_authorized?{}:legacyAuth
      current=id
      const expected=route(target)
      const installed=version(target)
      const approved={address:expected?.address,certificate:expected?.certificate,line_epoch:target.line_epoch,installed}
      const post=async(manifest='',board='')=>{
        const live=devices.value.find(d=>d.id===id)
        failure=words.value.changedTarget
        if(stale.value||!live?.online||live.in_call||!expected||route(live)?.certificate!==expected.certificate||
          route(live)?.address!==expected.address||version(live)!==installed||!Number.isSafeInteger(installed)||installed<=0||
          !Number.isSafeInteger(target.line_epoch)||live.line_epoch!==target.line_epoch) throw Error()
        if(!upgradeHealthy(live)||!Number.isFinite(Date.parse(live.last_seen))){
          failure=words.value.healthFailed
          throw Error()
        }
        failure=manifest?words.value.unknownUpdate:words.value.failedUpdate
        if(cached)return await writeJSON(endpoint,'POST',{action:'cached_update',id,...auth,manifest,board,target:approved},200,undefined,150000) as Preview
        const body=new FormData()
        body.append('metadata',JSON.stringify({id,...auth,manifest,target:approved}))
        body.append('package',pkg!)
        return await submitStickPackage(body) as Preview
      }
      notes.value[id]=words.value.progress+' · '+(index+1)+' / '+targets.length
      let preview:Preview
      try{preview=await post()}catch(e){
        if(!cached || !(e instanceof ApiError) || e.code!=='rsh_current')throw e
        notes.value[id]=updateWord(locale.value,'skipped')
        processed.value++
        continue
      }
      if(preview.state!=='preview'||preview.verified!==true||!Number.isSafeInteger(preview.epoch)||
        preview.epoch<=installed||!/^[a-f0-9]{64}$/i.test(preview.manifest_sha256)) throw Error()
      if(cached && !approvedPackages.some(p=>p.board===preview.board && p.epoch===preview.epoch))throw Error()
      const plan = checkSpace(preview.space, cached ? null : pkg!.size)
      if (preview.space !== undefined && (!plan || plan.blocked)) {
        failure = plan ? spaceSummary(locale.value, plan) : usageWord(locale.value, 'unavailable')
        throw Error()
      }
      if(disposed || stopAfter.value || !cached && !await requestConfirmation({message:plan ? spaceSummary(locale.value, plan) : undefined,title:words.value.submit+' · '+networkIP(target)+' · '+stickVersion(installed)+' → '+stickVersion(preview.epoch)}) || disposed || stopAfter.value){
        notes.value[id]=words.value.cancel
        break
      }
      notes.value[id]=updateWord(locale.value,'transmitting')+' · '+stickVersion(preview.epoch)
      const receipt=await post(preview.manifest_sha256,preview.board)
      if(receipt.state!=='received' || receipt.epoch!==preview.epoch || receipt.manifest_sha256!==preview.manifest_sha256 || !receipt.request_id) throw Error()
      notes.value[id]=words.value.queued
      const lastSeen=devices.value.find(d=>d.id===id)?.last_seen
      if(!lastSeen)throw Error()
      const observe=watchStickUpgrade(installed,receipt.epoch,lastSeen)
      let ready=false,confirmed=!target.update_authorized
      failure=words.value.healthTimeout
      // Cancellation stops the remaining batch. The submitted operation cannot
      // be cancelled, so continue observing it, without resubmitting the file.
      for(let n=0;n<96 && !disposed;n++){
        await new Promise(resolve=>setTimeout(resolve,5000))
        if(disposed) return
        const live=devices.value.find(d=>d.id===id)
        if(stale.value||!live?.online){observe();continue}
        if(live.line_epoch!==target.line_epoch || route(live)?.certificate!==expected?.certificate ||
          route(live)?.address!==expected?.address){
          failure=words.value.changedAfterUpdate
          throw Error()
        }
        if(!confirmed&&upgradeHealthy(live)&&live.registered&&(version(live)===receipt.epoch||n%4===3)){
            try{
              const end=await send('update_receipt',{id,target:targetOf(live)}) as UpdateObservation
              if(end.state==='received'&&end.epoch===receipt.epoch&&end.request_id===receipt.request_id&&end.manifest_sha256===receipt.manifest_sha256){
                if(end.phase==='restored'){failure=words.value.rollbackDetected;throw Error()}
                confirmed=end.phase==='confirmed'
              }
            }catch{if(failure===words.value.rollbackDetected)throw Error()}
          }
          if(!confirmed){notes.value[id]=updateWord(locale.value,'awaiting');continue}
          const result=observe({...live,version:version(live),registered:!target.registered||live.registered})
        if(result==='rollback'||result==='unhealthy'){
          failure=result==='rollback'?words.value.rollbackDetected:words.value.healthFailed
          throw Error()
        }
        if(result==='waiting'){
          notes.value[id]=updateWord(locale.value,'verifyingHealth')
          continue
        }
        ready=result==='ready'
        notes.value[id]=words.value.running+' · '+stickVersion(receipt.epoch)+' · '+(ready?2:1)+' / 2'
        if(ready)break
      }
      if(!confirmed)failure=words.value.unconfirmedReceipt
      if(!ready) throw Error()
      processed.value++
    }
  } catch (cause) {
    if(cause instanceof ApiError && cause.code==='rsh_update_space')failure=usageWord(locale.value, 'changed')
    else if(cause instanceof ApiError && cause.code?.startsWith("rsh_update_"))failure+=" · "+cause.code
    error.value=failure
    if(current)notes.value[current]=failure
  } finally {
    legacyAuth.password=''
    upgrading.value=false
    if(cached)void refreshUpdates()
  }
}
const address = ref('')
const pin = ref('')
const usbAddress = ref('')
const usbPin = ref('')
const mac = ref('')
const code = ref('')
const imported = ref(false)
const editing = ref('')
const busy = ref(false)
const scanning = ref(false)
const ip = ref('')
const username = ref('')
const password = ref('')
const success = ref('')
const advanced = ref<HTMLDetailsElement>()
const options = computed(() => [
  {key:'sync_sms', icon:MessagesSquare, name:words.value.collect, hint:words.value.collectHint},
  {key:'send_sms', icon:Send, name:words.value.sendSMS, hint:words.value.sendHint},
  {key:'calls', icon:Phone, name:words.value.control, hint:words.value.callHint},
  {key:'forward_sms', icon:ArrowUpRight, name:words.value.extra, hint:words.value.extraHint}
] as const)
const policy = ref<Policy>({calls:true,sync_sms:true,send_sms:true,forward_sms:false})
function change(p:Policy,k:keyof Policy) {
  const next = {...p,[k]:!p[k]}
  if (!next.sync_sms) next.forward_sms=false
  return next
}
async function discover(){
  if (scanning.value || fixtureMode) return
  scanning.value=true
  searched.value=false
  try {
    candidates.value=(await send('discover')).routes ?? []
    searched.value=true
  } catch {error.value=words.value.searchFailed}
  finally {scanning.value=false}
}
async function connect(){
  if (busy.value || upgrading.value) return
  const payload={allow_update:allowUpdate.value,address:ip.value,username:username.value.normalize('NFC'),password:password.value.normalize('NFC'),policy:policy.value}
  password.value=''
  await run('owner_pair',payload)
  if (!error.value) {success.value=payload.address+words.value.paired;ip.value=''}
}
function networkIP(d:Device){
  return d.transport==='usb' && d.paths.usb ? d.paths.usb.address : d.paths.wifi?.address || d.paths.usb?.address
}
function lineForDevice(device: Device) {
  if (!device.online || !device.registered) return undefined
  return props.lines?.find(line => !line.module_only && line.device_imei === device.id)
}
function deviceLabel(device: Device) {
  return lineDisplayLabel(lineForDevice(device) || { id: device.id, operator: device.operator })
}
function usage(h:Health){
  return h.memory_total_bytes && h.memory_available_bytes!=null ? Math.round(100*(1-h.memory_available_bytes/h.memory_total_bytes))+'%' : '—'
}
function age(seconds:number){
  if (!seconds) return '—'
  return Math.floor(seconds/3600)+words.value.hours+Math.floor(seconds%3600/60)+words.value.minutes
}
let revision=0
const error = ref('')
const searched = ref(false)
const endpoint = '/api/v1/nodes/rustsimhub-transport'
let refreshTimer: ReturnType<typeof setInterval> | undefined
let disposed = false
let refreshing = false

async function send(action: string, extra: Record<string, unknown> = {}) {
  return await writeJSON(endpoint, 'POST', { action, ...extra }, 200, undefined, 32000) as Response
}
async function run(action: string, extra: Record<string, unknown> = {}) {
  if (fixtureMode || busy.value || upgrading.value) return
  busy.value = true
  revision++
  success.value=''
  error.value = ''
  try {
    const result = await send(action, extra)
    if (action === 'list') {devices.value = result.devices ?? [];stale.value=false}
    else if (result.device) devices.value=[...devices.value.filter(d=>d.id!==result.device?.id),result.device].sort((a,b)=>a.id.localeCompare(b.id))
    else if (action === 'remove') devices.value=devices.value.filter(d=>d.id!==extra.id)
  } catch (e) {
    if(action==='list') stale.value=true
    const tips:Record<string,string>={
      rsh_grant_failed:words.value.grantFailed,
      rsh_invalid:words.value.bad,
      rsh_https:words.value.secure,
      rsh_duplicate:words.value.duplicate,
      rsh_denied:action==='policy'?words.value.active:words.value.denied,
      rsh_busy:words.value.pending,
      rsh_unknown:words.value.unknown
    }
    error.value=(e instanceof ApiError && e.code && tips[e.code]) || words.value.failed
  }
  finally { busy.value = false }
}
function choose(route: Route) {
  ip.value=route.address
  if (route.address.startsWith('10.55.0.')) {
    usbAddress.value = route.address
    usbPin.value = route.certificate
  } else {
    address.value = route.address
    pin.value = route.certificate
  }
}
async function pair() {
  const paths: Paths = {}
  if (address.value) paths.wifi = { address: address.value, certificate: pin.value }
  if (usbAddress.value) paths.usb = { address: usbAddress.value, certificate: usbPin.value }
  if (mac.value) paths.bluetooth = mac.value
  if (!Object.keys(paths).length) { error.value = words.value.failed; return }
  if (!await requestConfirmation({ title: words.value.confirm })) return
  try {
    if (editing.value) await run('paths', { paths, id: editing.value })
    else await run('pair', { paths, code: code.value, policy:policy.value, import_bluetooth: imported.value })
    if (!error.value) editing.value = ''
  }
  finally { code.value = '' }
}
function edit(device: Device) {
  if (advanced.value) {
    advanced.value.open=true
    advanced.value.scrollIntoView({block:'nearest'})
  }
  editing.value = device.id
  address.value = device.paths.wifi?.address ?? ''
  pin.value = device.paths.wifi?.certificate ?? ''
  usbAddress.value = device.paths.usb?.address ?? ''
  usbPin.value = device.paths.usb?.certificate ?? ''
  mac.value = device.paths.bluetooth ?? ''
}
async function remove(device: Device) {
  if (await requestConfirmation({ title: words.value.removeConfirm })) await run('remove', { id: device.id })
}
onMounted(async () => {
  await run('list')
  if (disposed) return
  if (!fixtureMode && !error.value && !devices.value.length) void discover()
  autoCatalog.value=!fixtureMode && automaticCatalogEnabled()
  if(autoCatalog.value && !error.value)automaticCheck()
  // Keep the online/transport badge live without replacing the form or
  // repeatedly scanning the network while the operator has a device bound.
  refreshTimer = setInterval(async () => {
    if (fixtureMode || busy.value || refreshing || (!upgrading.value && document.visibilityState !== 'visible')) return
    refreshing = true
    const before=revision
    try {
      const result = await send('list')
      if (!disposed && !busy.value && before===revision) {devices.value = result.devices ?? [];stale.value=false}
    }
    catch { if (!disposed && before===revision) stale.value=true }
    finally { refreshing = false }
  }, 5000)
})
onUnmounted(() => {
  disposed = true
  grantPass.value=ownerPass.value=password.value=''
  if (refreshTimer !== undefined) clearInterval(refreshTimer)
})
</script>

<template>
  <section class="rsh-transport">
    <div class="rsh-row">
      <h2><Radio :size="20"/> {{ words.addDevice }}</h2>
      <button type="button" :disabled="scanning || fixtureMode" @click="discover"><Search :size="15"/>{{ scanning ? words.searching : words.discover }}</button>
    </div>
    <p>{{ words.credentials }}</p>
    <p v-if="success" class="rsh-online" role="status">{{ success }}</p>
    <div v-if="searched && !candidates.length && !scanning">{{ words.empty }}</div>
    <ul v-if="candidates.length" class="found">
      <li v-for="route in candidates" :key="route.address">
        <button type="button" :class="{chosen:ip===route.address}" :disabled="busy" @click="choose(route)"><Smartphone :size="15"/>{{ route.address }}</button>
      </li>
    </ul>
    <form @submit.prevent="connect" autocomplete="off">
      <div class="rsh-grid">
        <label>{{ words.ip }}<input v-model.trim="ip" required placeholder="192.168.1.20" maxlength="15" inputmode="decimal" /></label>
        <label>{{ words.username }}<input v-model.trim="username" required autocomplete="off" maxlength="128" :placeholder="words.nameHint" /></label>
        <label>{{ words.password }}<input v-model="password" type="password" required autocomplete="new-password" minlength="8" maxlength="64" :placeholder="words.passwordHint" /></label>
      </div>
      <h3 class="service">{{ words.permissions }}</h3>
      <label class="rsh-check"><input v-model="allowUpdate" class="ui-check" type="checkbox" :disabled="busy"/>{{words.pairUpdate}}</label>
      <div class="options">
        <button v-for="o in options" :key="o.key" type="button" role="switch" :aria-checked="policy[o.key]" :disabled="busy || upgrading || (o.key==='forward_sms' && !policy.sync_sms)" @click="policy=change(policy,o.key)">
          <component :is="o.icon" :size="17"/><span>{{o.name}}<small>{{o.hint}}</small></span><i/>
        </button>
      </div>
      <div class="rsh-row"><small>{{ words.independent }}</small>
        <button type="submit" class="primary" :disabled="busy || upgrading || fixtureMode"><ShieldCheck :size="17"/>{{busy?words.saving:words.enroll}}</button>
      </div>
    </form>
    <StandbyPlan :devices="devices" :disabled="busy || upgrading || stale || scanning" @refresh="run('list')" />
    <details ref="advanced">
    <summary class="ui-disclosure-summary">{{ words.advanced }}</summary>
    <p>{{ words.hint }}</p>
    <form @submit.prevent="pair">
      <div class="rsh-grid">
        <label>{{ words.wifi }}<input v-model.trim="address" autocomplete="off" placeholder="192.168.1.20" maxlength="15" /></label>
        <label>{{ words.cert }}<input v-model.trim="pin" autocomplete="off" spellcheck="false" maxlength="64" :required="!!address" pattern="[0-9a-fA-F]{64}" /></label>
        <label>{{ words.usb }}<input v-model.trim="usbAddress" autocomplete="off" placeholder="10.55.0.2" maxlength="15" /></label>
        <label>{{ words.cert }}<input v-model.trim="usbPin" autocomplete="off" spellcheck="false" maxlength="64" :required="!!usbAddress" pattern="[0-9a-fA-F]{64}" /></label>
        <label>{{ words.bluetooth }}<input v-model.trim="mac" placeholder="AA:BB:CC:DD:EE:FF" maxlength="17" autocomplete="off" /></label>
        <label v-if="!imported && !editing">{{ words.code }}<input v-model.trim="code" required pattern="[0-9]{6}" maxlength="6" inputmode="numeric" autocomplete="off" type="password" /></label>
      </div>
      <label v-if="!editing" class="rsh-check"><input v-model="imported" class="ui-check" type="checkbox" />{{ words.import }}</label>
      <div class="rsh-row"><button type="submit" :disabled="busy || upgrading || fixtureMode">{{ editing ? words.save : words.pair }}</button><button v-if="editing" type="button" @click="editing = ''">{{ words.cancel }}</button><small>{{ words.order }}</small></div>
    </form>
    </details>
    <div v-if="batchSize" class="batch-progress">
      <label>{{ updateWord(locale,'completed') }} · {{processed}} / {{batchSize}}
        <progress :max="batchSize" :value="processed"/>
      </label>
      <p v-for="(note,id) in notes" :key="id" role="status">{{noteNames[id]}} · {{note}}</p>
    </div>
    <form v-if="stickItems.length" class="lan-update" autocomplete="off" @submit.prevent="upgrade(true)">
      <div class="rsh-row">
        <h3><UpdateRing :size="30" :progress="progressOf(stickItems)" :active="upgrading||isWorking(stickItems)" :ready="!!readyEpoch&&!upgrading"/>{{updateWord(locale,'stick')}} {{stickVersion(readyEpoch || stickItems[0]?.epoch)}}</h3>
        <small role="status">{{isWorking(stickItems)?updateWord(locale,'downloading')+' '+Math.floor(progressOf(stickItems)*100)+'%':readyEpoch?outdated.length+' '+updateWord(locale,'sticks'):updateWord(locale,'available')}}</small>
      </div>
      <p>{{updateWord(locale,'sticksHint')}} {{updateWord(locale,'busySticks')}}</p>
      <div v-if="readyEpoch" class="rsh-row">
        <label v-for="d in outdated" :key="d.id" class="rsh-check">
          <input v-model="cachedSelection" type="checkbox" class="ui-check" :disabled="upgrading" :value="d.id" />
          {{ networkIP(d) }} · {{ stickVersion(installedVersion(d)) }}
        </label>
        <button type="button" v-if="cachedSelection.length" :disabled="upgrading" @click="cachedSelection=[]">{{words.clearSelection}}</button>
      </div>
      <div v-if="readyEpoch" class="rsh-row update-login">
        <input v-if="cacheLogin" v-model.trim="ownerName" required autocomplete="off" maxlength="32" :disabled="upgrading" :aria-label="words.username" :placeholder="words.username"/>
        <input v-if="cacheLogin" v-model="ownerPass" type="password" required minlength="8" maxlength="64" autocomplete="new-password" :disabled="upgrading" :aria-label="words.password" :placeholder="words.password"/>
        <button v-if="upgrading" type="button" :disabled="stopAfter" @click="stopAfter=true">{{words.cancelBatch}}</button>
        <button v-else class="primary" type="submit" :disabled="fixtureMode||busy||catalogBusy||stale||!chosen.length||chosen.length!==cachedSelection.length">{{updateWord(locale,'updateAll')}}</button>
      </div>
    </form>
    <details v-if="devices.length || upgrading || Object.keys(notes).length">
      <summary class="ui-disclosure-summary">{{ words.upgrade }}<span v-if="catalog.length"> · {{catalog.length}} {{words.catalogPackages}}</span></summary>
      <label class="rsh-check"><input class="ui-switch auto-catalog" type="checkbox" :checked="autoCatalog" :disabled="fixtureMode||busy||catalogBusy||upgrading" @change="setAutoCheck"/>{{words.autoCatalog}}</label>
      <small>{{words.autoCatalogHint}}</small>
      <p class="rsh-error" v-if="preferenceError" role="alert">{{words.preferenceFailed}}</p>
      <h3>{{words.grantTitle}}</h3>
      <p>{{words.grantManual}}</p>
      <div v-for="d in devices" :key="'grant-'+d.id" class="rsh-row">
        <span>{{networkIP(d)||d.id}} · {{d.update_authorized?(words.authorized):(words.notAuthorized)}}</span>
        <button v-if="d.update_authorized" class="verify-installed" type="button" :disabled="busy||upgrading||stale||!d.online||d.in_call||fixtureMode||!routeOf(d)" @click="checkInstalled(d)">{{words.checkInstalled}}</button>
        <button type="button" :disabled="busy||upgrading||!d.online||d.in_call||fixtureMode" @click="grantPass='';grantName='';grantID=grantID===d.id?'':d.id">{{d.update_authorized?(words.revoke):(words.authorize)}}</button>
        <small v-if="d.update_authorized && d.online && !stale && verification?.key===verificationKey(d)" role="status">{{verification.message}}</small>
      </div>
      <form v-if="grantDevice" autocomplete="off" @submit.prevent="grant">
        <p>{{networkIP(grantDevice)}} · {{words.grantHint}}</p>
        <div class="rsh-row">
          <input v-model.trim="grantName" :placeholder="words.username" :aria-label="words.username" required maxlength="128" autocomplete="off"/>
          <input v-model="grantPass" type="password" :aria-label="words.password" :placeholder="words.password" required minlength="8" maxlength="64" autocomplete="new-password"/>
          <button type="submit" :disabled="busy||upgrading||stale">{{grantDevice.update_authorized?(words.confirmRevoke):(words.confirmGrant)}}</button>
        </div>
      </form>
      <h3>{{words.manualUpdate}}</h3>
      <p>{{words.batch}}</p>
      <div class="rsh-row">
        <button class="check-releases" type="button" :disabled="fixtureMode||busy||catalogBusy||upgrading" @click="checkReleases">{{words.checkCatalog}}</button>
        <small role="status">{{catalogStatus}}</small>
      </div>
      <div v-if="catalog.length" class="found">
        <button v-for="entry in catalog" :key="entry.key" class="get-release" :title="entry.name" type="button" :disabled="busy||catalogBusy||upgrading" @click="chooseRelease(entry)">{{packageLabel(entry.name,entry.tag)}} · {{mib(entry.size)}}</button>
      </div>
      <p v-if="file">{{words.selectedPackage}} · {{file.name}} · {{mib(file.size)}}</p>
      <p>{{fleetWord(locale,'eachDeviceVerifiesTheSignature')}}</p>
      <button type="button" :disabled="upgrading" @click="selected=eligible.filter(d=>visible.includes(d)).map(d=>d.id)">{{fleetWord(locale,'selectVisibleIdleDevices')}} · {{selected.length}}</button>
      <form autocomplete="off" @submit.prevent="upgrade()">
        <button v-if="selected.length && !upgrading" type="button" @click="selected=[]">{{words.clearSelection}}</button>
        <div class="found">
          <label v-for="d in eligible" :key="d.id" class="rsh-check">
            <input v-model="selected" class="ui-check" type="checkbox" :value="d.id" :disabled="upgrading"/> {{ networkIP(d) }} · {{ stickVersion(installedVersion(d)) }}
          </label>
          <small v-if="!eligible.length">{{ words.unable }}</small>
        </div>
        <div class="rsh-grid">
          <label v-if="manualLogin">{{ words.username }}<input v-model.trim="ownerName" required autocomplete="off" maxlength="32" :disabled="upgrading"/></label>
          <label v-if="manualLogin">{{ words.password }}<input v-model="ownerPass" type="password" required minlength="8" maxlength="64" autocomplete="new-password" :disabled="upgrading"/></label>
          <label>.rshapp<input ref="packageInput" type="file" accept=".rshapp" :required="!file" :disabled="upgrading||catalogBusy" @change="chooseFile"/></label>
        </div>
        <div class="rsh-row">
          <button v-if="upgrading" type="button" :disabled="stopAfter" @click="stopAfter=true">{{words.cancelBatch}}</button>
          <button v-else type="submit" :disabled="busy || catalogBusy || stale || !file || !eligible.some(d=>selected.includes(d.id))">{{words.check}}</button>
        </div>
      </form>
    </details>
    <p v-if="error" role="alert" class="rsh-error">{{ error }}</p>
    <div class="rsh-row"><h3>{{ words.devices }}</h3><button type="button" :disabled="busy || upgrading || fixtureMode" @click="run('list')"><RefreshCw :size="14"/>{{ words.refresh }}</button></div>
    <BatchPolicyPanel v-if="devices.length>1" :disabled="fixtureMode||stale||upgrading||busy" :endpoint="endpoint"
      :items="devices.filter(d=>d.policy).map(d=>({id:d.id,label:deviceLabel(d),available:d.online&&!d.in_call&&Number.isSafeInteger(d.line_epoch)&&d.line_epoch>0,epoch:d.line_epoch,policy:d.policy}))" @refresh="run('list')"/>
    <p v-if="stale" role="alert" class="rsh-error">{{ fleetWord(locale,'showingLastKnownStateRefresh') }}</p>
    <div v-if="devices.length" class="fleet-controls">
      <strong>{{devices.filter(reachable).length}} / {{devices.length}} {{words.online}} · {{alertCount}} {{fleetWord(locale,'alerts')}}</strong>
      <button class="fleet-inspect" type="button" :disabled="busy||upgrading||fixtureMode||microphone==='micWaiting'" :title="words.checkHint" @click="runChecks">{{fleetWord(locale,'inspect')}} · {{words.microphone}}</button>
      <input v-model="query" type="search" :aria-label="fleetWord(locale,'searchDevices')" :placeholder="fleetWord(locale,'ipCarrierVersionId')"/>
      <SelectControl v-model="filter" compact :label="fleetWord(locale,'filter')" :options="[{value:'all',label:fleetWord(locale,'all')},{value:'online',label:words.online},{value:'calls',label:words.talking},{value:'alert',label:fleetWord(locale,'alerts')}]"/>
      <SelectControl v-model="sort" compact :label="fleetWord(locale,'sort')" :options="[{value:'state',label:fleetWord(locale,'callsFirst')},{value:'temperature',label:words.temperature+' ↓'},{value:'ip',label:'IP ↑'}]"/>
      <button type="button" @click="compact=!compact">{{compact?(fleetWord(locale,'cards')):(fleetWord(locale,'compact'))}}</button>
    </div>
    <p v-if="devices.length" class="check-hint">{{words.checkHint}}</p>
    <p v-if="microphone" role="status" class="mic-status">{{words.microphone}} · {{words[microphone]}}</p>
    <p v-if="devices.length&&!visible.length">{{fleetWord(locale,'noMatchingDevices')}}</p>
    <ul class="rsh-list" :class="{compact}">
      <li v-for="device in visible" :key="device.id">
        <div class="rsh-row"><h3><Activity :size="17"/>{{ deviceLabel(device) }}</h3><span :class="reachable(device) ? 'rsh-online' : ''">{{ reachable(device) ? words.online : words.offline }} · {{ words.links[device.transport] || '—' }}</span></div>
        <small>{{ networkIP(device) || device.id }} · {{ words.version }} {{ stickVersion(installedVersion(device)) }} · {{device.online ? (device.in_call ? words.talking : device.registered ? words.registered : words.waiting) : reachable(device) ? words.waiting : words.offlineLabel}}</small>
        <p v-if="alerts(device).length" role="status" class="fleet-warn">{{issueText(device)}}</p>
        <NodeStability v-if="device.diagnostics?.availability" :diagnostics="device.diagnostics" />
        <div v-if="device.online && device.resources" class="stats">
          <span>{{ words.temperature }} <b>{{ device.resources.temperature_c == null ? '—' : +device.resources.temperature_c.toFixed(1)+' °C' }}</b></span>
          <span>CPU <b>{{ device.resources.cpu_percent == null ? '—' : Math.round(device.resources.cpu_percent)+'%' }}</b></span>
          <span>{{ words.memory }} <b>{{ usage(device.resources) }}</b></span>
          <span>{{ words.uptime }} <b>{{ age(device.resources.uptime_seconds) }}</b></span>
        </div>
        <details v-if="device.diagnostics" class="fleet-diagnostics" :open="showChecks">
          <summary class="ui-disclosure-summary">{{fleetWord(locale,'lineHealthTrends')}} · {{device.diagnostics.signal==null?'—':device.diagnostics.signal+'%'}} · {{fleetWord(locale,'appFree')}} {{mib(device.resources.app_storage_free_bytes)}}</summary>
          <p v-if="device.online">{{device.resources.access_technologies?.join(' / ').toUpperCase()||'—'}} · IMS {{device.diagnostics.voice==='unknown'?(fleetWord(locale,'unverified')):device.diagnostics.voice}} · PCM {{device.diagnostics.pcm?device.diagnostics.pcm+' Hz':'—'}} · {{fleetWord(locale,'smsPending')}} {{device.diagnostics.pending}}</p>
          <small>{{fleetWord(locale,'imsShowsARecentLine')}}</small>
          <p>{{fleetWord(locale,'routeChanges')}} {{device.diagnostics.switches}} · {{fleetWord(locale,'restarts')}} {{device.diagnostics.restarts}} · {{fleetWord(locale,'dataFree')}} {{mib(device.resources.data_storage_free_bytes)}}</p>
          <SelectControl :model-value="metric" compact :label="fleetWord(locale,'metric')" :options="Object.entries(metrics).map(([value,label])=>({value,label}))" @update:model-value="metric=$event as Metric"/>
          <div class="fleet-chart"><i v-for="point in points(device)" :key="point.at" :title="point.label" :class="{'reboot-point':point.reboot}" :style="{height:point.height+'%'}"/></div>
          <small v-if="device.diagnostics.restarts">{{words.rebootLegend}} · </small>
          <small>{{fleetWord(locale,'upTo120SamplesGaps')}}</small>
        </details>
        <details v-if="devices.length>1 && device.policy">
          <summary class="ui-disclosure-summary">{{fleetWord(locale,'copy')}}</summary>
          <p>{{fleetWord(locale,'copyInfo')}}</p>
          <button v-for="src in devices.filter(other=>other.id!==device.id && other.policy)" :key="src.id" type="button" :disabled="busy||stale||upgrading||device.in_call" @click="migrate(device,src.id)">{{networkIP(src)||src.id}} · {{policyLabel(src.policy)}}</button>
        </details>
        <details v-if="device.route_revisions?.length">
          <summary class="ui-disclosure-summary">{{fleetWord(locale,'routeHistory')}} · {{device.route_revisions.length}}</summary>
          <small>{{fleetWord(locale,'routeInfo')}}</small>
          <div class="rsh-row" v-for="rev in device.route_revisions" :key="rev">
            <small>{{new Date(rev).toLocaleString()}}</small>
            <button type="button" :disabled="busy||upgrading||device.in_call||stale" @click="restorePaths(device,rev)">{{fleetWord(locale,'routeRestore')}}</button>
          </div>
        </details>
        <details v-if="device.backups?.length">
          <summary class="ui-disclosure-summary">{{fleetWord(locale,'policyHistory')}} · {{device.backups.length}}</summary>
          <div class="rsh-row" v-for="b in device.backups" :key="b.revision"><small>{{new Date(b.revision).toLocaleString()}} · {{policyLabel(b.policy)}}</small><button type="button" :disabled="busy||upgrading||device.in_call" @click="restore(device,b)">{{fleetWord(locale,'restore')}}</button></div>
        </details>
        <div v-if="device.policy" class="options managed">
          <button v-for="o in options" :key="o.key" type="button" role="switch" :title="o.hint" :aria-checked="device.policy[o.key]" :disabled="busy || upgrading || (o.key==='forward_sms' && !device.policy.sync_sms) || (o.key==='calls' && device.in_call)" @click="run('policy',{id:device.id,policy:change(device.policy,o.key)})">{{ o.name }}<i/></button>
        </div>
        <a v-if="networkIP(device)" :href="'https://'+networkIP(device)+':8443/'" target="_blank" rel="noreferrer">{{ words.console }} ↗</a>
        <button type="button" :disabled="busy" @click="edit(device)">{{ words.edit }}</button>
        <button type="button" :disabled="busy || upgrading" @click="remove(device)">{{ words.remove }}</button>
      </li>
    </ul>
  </section>
</template>
<style scoped>
.batch-progress{display:grid;gap:6px;overflow-wrap:anywhere}
.batch-progress label{display:grid;gap:4px}
.batch-progress progress{accent-color:var(--accent);width:100%;height:8px}
.rsh-transport{margin-top:20px;padding:clamp(14px,3vw,20px);border:1px solid var(--border);border-radius:14px;background:var(--surface);overflow-wrap:anywhere}
.rsh-transport h2,.rsh-transport h3{margin:0;font-size:17px}
.rsh-transport p,.rsh-transport small,.rsh-transport code{color:var(--muted);line-height:1.6}
.rsh-row{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:10px;margin:8px 0}
.rsh-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,220px),1fr));gap:12px}
.rsh-grid label{display:grid;gap:6px;min-width:0}
.rsh-grid input{width:100%;min-width:0;padding:10px;background:var(--surface-subtle);color:var(--text);border:1px solid var(--border);border-radius:8px}
.rsh-transport button{padding:8px 12px;border-radius:8px;border:1px solid var(--border);color:var(--text);background:var(--surface-subtle);cursor:pointer}
.rsh-transport button:disabled{opacity:.5;cursor:default}
.rsh-check{display:flex;gap:8px;align-items:center;margin:12px 0}
.rsh-list{list-style:none;padding:0;margin:12px 0}
.rsh-list li{padding:10px 0;border-top:1px solid var(--border)}
.rsh-list code{display:block;word-break:break-all}
.rsh-online{color:#35bf97}.rsh-error{color:#ef776c}
.rsh-transport{margin:0 auto;padding:clamp(14px,2.4vw,26px);max-width:1150px}
.rsh-transport :is(button,h2,h3){display:inline-flex;align-items:center;gap:8px}
.rsh-transport button:hover:not(:disabled),.rsh-transport button.chosen{border-color:var(--accent);color:var(--accent)}
.rsh-transport button.primary{background:var(--accent);color:#071728;padding:12px 22px;font-weight:650}
.rsh-transport button.primary:hover:not(:disabled){color:#071728;filter:brightness(1.08)}
.rsh-transport :is(p,summary,small){font-size:13px}
.rsh-transport :is(summary,a){cursor:pointer;color:var(--accent);margin:12px 10px 12px 0}
.rsh-transport details{margin:18px 0;border-block:1px solid var(--border)}
.rsh-transport .service{margin-top:22px;font-size:15px}
.lan-update{margin:18px 0;padding:14px 16px;border:1px solid var(--accent-border,var(--border));border-radius:14px;background:var(--accent-soft)}
.lan-update p,.lan-update .rsh-row{margin:6px 0}
.update-login input{flex:1 1 170px;min-width:0;padding:10px;background:var(--surface);color:var(--text);border:1px solid var(--border);border-radius:8px}
.found,.stats{display:flex;flex-wrap:wrap;gap:10px;padding:0;list-style:none;margin:14px 0}
.stats span{flex:1 1 105px;color:var(--muted);font-size:13px}.stats b{display:block;font-size:17px;color:var(--text)}
.options{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:10px;margin:12px 0 18px}
.options.managed{grid-template-columns:repeat(auto-fit,minmax(min(100%,175px),1fr))}
.options button{justify-content:space-between;text-align:left;font-weight:600;padding:12px}
.options span{flex:1}.options small{display:block;font-weight:400;margin-top:4px}
.options i{flex:0 0 34px;background:var(--muted);border-radius:20px;padding:3px}
.options i:after{content:'';display:block;border-radius:50%;background:white;width:14px;height:14px}
.options [aria-checked=true] i{background:#1689e3}.options [aria-checked=true] i:after{margin-left:auto}
.rsh-list button{margin:3px}.rsh-transport .rsh-online{color:var(--success)}
.rsh-transport{container-type:inline-size;background:linear-gradient(145deg,color-mix(in srgb,var(--accent) 5%,var(--surface)),var(--surface) 43%)}
.rsh-transport>p{margin:6px 0 18px}
.rsh-transport>.rsh-row:first-child{margin-top:0}
.rsh-transport h2{font-size:20px}.rsh-transport h2 svg,.options button svg{color:var(--accent)}
.rsh-transport .rsh-grid label{font-size:14px}
.rsh-transport .service{color:var(--text)}
.options small{font-size:12px;font-weight:400}
.options:not(.managed) button[aria-checked=true]{border-color:color-mix(in srgb,var(--accent) 28%,var(--border))}
@container (max-width:600px){
 .options{grid-template-columns:1fr}
 .rsh-grid{grid-template-columns:1fr}
 .rsh-transport button.primary{justify-content:center;width:100%}
}
.fleet-controls{display:flex;align-items:center;gap:8px;flex-wrap:wrap}
.fleet-controls input{flex:1 1 180px;min-width:0}
.rsh-list:not(.compact) li{background:var(--surface-subtle);padding:16px;margin:12px 0;border:1px solid var(--border);border-radius:16px}
.rsh-list.compact li>:is(.stats,.options,a,button,small){display:none}
.rsh-list summary{cursor:pointer;padding:10px 0;color:var(--accent);font-size:14px}
.rsh-list .fleet-warn{color:var(--text);font-weight:600;border-left:3px solid #ed9e37;padding-left:10px}
.fleet-chart{height:72px;display:flex;align-items:flex-end;gap:1px;border-bottom:1px solid var(--border);margin:10px 0}
.fleet-chart i{flex:1;max-width:15px;background:var(--accent);border-radius:3px 3px 0 0}
.fleet-chart i.reboot-point{background:#ed9e37;min-height:8px}
.rsh-transport .mic-status{font-weight:600;color:var(--text);padding:10px 14px;border:1px solid var(--border);border-radius:12px;background:var(--surface-subtle)}
.rsh-transport .check-hint{margin-top:10px}
</style>
