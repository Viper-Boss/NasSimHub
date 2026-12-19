<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { Radio, Activity, Smartphone, Phone, Send, MessagesSquare, ArrowUpRight, RefreshCw, Search, ShieldCheck } from '@lucide/vue'
import { ApiError } from '../api/types'
import { fixtureMode, writeJSON, submitStickPackage } from '../api/client'
import { useI18n } from 'vue-i18n'
import { requestConfirmation } from '../state/confirmation'
import { transportWords } from '../i18n/rustSimHubTransport'

type Route = { address: string; certificate: string }
type Paths = { usb?: Route; wifi?: Route; bluetooth?: string }
type Policy = { calls:boolean; sync_sms:boolean; send_sms:boolean; forward_sms:boolean }
type Health = { firmware_epoch:number; build_epoch:number; temperature_c:number|null; cpu_percent:number|null; memory_total_bytes:number; memory_available_bytes:number|null; uptime_seconds:number }
type Device = { policy:Policy; resources:Health; operator:string; registered:boolean; in_call:boolean; last_seen:string; id: string; paths: Paths; transport: string; online: boolean; line_epoch: number }
type Response = { routes?: Route[]; devices?: Device[]; device?: Device }
const { locale } = useI18n()
const words = computed(() => transportWords(locale.value))
const devices = ref<Device[]>([])
const candidates = ref<Route[]>([])
const selected = ref<string[]>([])
const ownerName=ref('')
const ownerPass=ref('')
const file=ref<File>()
const upgrading=ref(false)
const stopAfter=ref(false)
const notes=ref<Record<string,string>>({})
const eligible=computed(()=>devices.value.filter(d=>d.online && !d.in_call && networkIP(d)))
function chooseFile(e:Event){
  file.value=(e.target as HTMLInputElement).files?.[0]
}
async function upgrade(){
  const pkg=file.value
  if(!pkg || busy.value || upgrading.value || fixtureMode) return
  const targets=eligible.value.filter(d=>selected.value.includes(d.id))
  upgrading.value=true
  stopAfter.value=false
  error.value=''
  notes.value={}
  const auth={username:ownerName.value.normalize('NFC'),password:ownerPass.value.normalize('NFC')}
  ownerPass.value=''
  const post=async(id:string,manifest='')=>{
    const body=new FormData()
    body.append('metadata',JSON.stringify({id,...auth,manifest}))
    body.append('package',pkg)
    return await submitStickPackage(body) as {epoch:number; manifest_sha256:string; state:string}
  }
  try {
    for(const target of targets){
      if(disposed || stopAfter.value) break
      const id=target.id
      notes.value[id]=words.value.progress
      const preview=await post(id)
      if(preview.state!=='preview' || preview.epoch<=(target.resources.firmware_epoch || target.resources.build_epoch || 0)) throw Error()
      if(disposed || stopAfter.value || !await requestConfirmation({title:words.value.submit+' · '+networkIP(target)+' → '+preview.epoch})){
        notes.value[id]=words.value.cancel
        break
      }
      if(disposed || stopAfter.value) break
      const receipt=await post(id,preview.manifest_sha256)
      if(receipt.state!=='received' || receipt.epoch!==preview.epoch) throw Error()
      notes.value[id]=words.value.queued
      let observed=false
      for(let n=0;n<96 && !disposed && !stopAfter.value;n++){
        await new Promise(resolve=>setTimeout(resolve,5000))
        const live=devices.value.find(d=>d.id===id)
        if(live?.online && (live.resources.firmware_epoch || live.resources.build_epoch)===receipt.epoch){
          observed=true
          notes.value[id]=words.value.running+' · '+receipt.epoch
          break
        }
      }
      if(!observed && !stopAfter.value) throw Error()
    }
  } catch {
    error.value=words.value.failedUpdate
    for(const id in notes.value) if(notes.value[id]===words.value.progress) notes.value[id]=words.value.failedUpdate
  } finally {
    auth.password=''
    upgrading.value=false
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
  const payload={address:ip.value,username:username.value.normalize('NFC'),password:password.value.normalize('NFC'),policy:policy.value}
  password.value=''
  await run('owner_pair',payload)
  if (!error.value) {success.value=payload.address+words.value.paired;ip.value=''}
}
function networkIP(d:Device){
  return d.transport==='usb' && d.paths.usb ? d.paths.usb.address : d.paths.wifi?.address || d.paths.usb?.address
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
    if (action === 'list') devices.value = result.devices ?? []
    else if (result.device) devices.value=[...devices.value.filter(d=>d.id!==result.device?.id),result.device].sort((a,b)=>a.id.localeCompare(b.id))
    else if (action === 'remove') devices.value=devices.value.filter(d=>d.id!==extra.id)
  } catch (e) {
    const tips:Record<string,string>={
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
  // Keep the online/transport badge live without replacing the form or
  // repeatedly scanning the network while the operator has a device bound.
  refreshTimer = setInterval(async () => {
    if (fixtureMode || busy.value || refreshing || document.visibilityState !== 'visible') return
    refreshing = true
    const before=revision
    try {
      const result = await send('list')
      if (!disposed && !busy.value && before===revision) devices.value = result.devices ?? []
    }
    catch { /* Preserve the last observed state until an explicit refresh. */ }
    finally { refreshing = false }
  }, 5000)
})
onUnmounted(() => {
  disposed = true
  ownerPass.value=password.value=''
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
      <div class="options">
        <button v-for="o in options" :key="o.key" type="button" role="switch" :aria-checked="policy[o.key]" :disabled="busy || upgrading || (o.key==='forward_sms' && !policy.sync_sms)" @click="policy=change(policy,o.key)">
          <component :is="o.icon" :size="17"/><span>{{o.name}}<small>{{o.hint}}</small></span><i/>
        </button>
      </div>
      <div class="rsh-row"><small>{{ words.independent }}</small>
        <button type="submit" class="primary" :disabled="busy || upgrading || fixtureMode"><ShieldCheck :size="17"/>{{busy?words.saving:words.enroll}}</button>
      </div>
    </form>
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
    <details v-if="devices.length">
      <summary class="ui-disclosure-summary">{{ words.upgrade }}</summary>
      <p>{{words.batch}}</p>
      <form autocomplete="off" @submit.prevent="upgrade">
        <div class="found">
          <label v-for="d in eligible" :key="d.id" class="rsh-check">
            <input v-model="selected" class="ui-check" type="checkbox" :value="d.id" :disabled="upgrading"/> {{ networkIP(d) }}
          </label>
          <small v-if="!eligible.length">{{ words.unable }}</small>
        </div>
        <div class="rsh-grid">
          <label>{{ words.username }}<input v-model.trim="ownerName" required autocomplete="off" maxlength="32" :disabled="upgrading"/></label>
          <label>{{ words.password }}<input v-model="ownerPass" type="password" required minlength="8" maxlength="64" autocomplete="new-password" :disabled="upgrading"/></label>
          <label>.rshapp<input type="file" accept=".rshapp" required :disabled="upgrading" @change="chooseFile"/></label>
        </div>
        <div class="rsh-row">
          <button v-if="upgrading" type="button" :disabled="stopAfter" @click="stopAfter=true">{{words.cancelBatch}}</button>
          <button v-else type="submit" :disabled="busy || !file || !eligible.some(d=>selected.includes(d.id))">{{words.check}}</button>
        </div>
        <p v-for="(note,id) in notes" :key="id" role="status">{{id}} · {{note}}</p>
      </form>
    </details>
    <p v-if="error" role="alert" class="rsh-error">{{ error }}</p>
    <div class="rsh-row"><h3>{{ words.devices }}</h3><button type="button" :disabled="busy || upgrading || fixtureMode" @click="run('list')"><RefreshCw :size="14"/>{{ words.refresh }}</button></div>
    <ul class="rsh-list">
      <li v-for="device in devices" :key="device.id">
        <div class="rsh-row"><h3><Activity :size="17"/>{{ networkIP(device) || device.id }} · {{device.operator || 'RustSimHub'}}</h3><span :class="device.online ? 'rsh-online' : ''">{{ device.online ? words.online : words.offline }} · {{ words.links[device.transport] || '—' }}</span></div>
        <small>{{device.id}} · {{ words.version }} {{ device.resources?.firmware_epoch || device.resources?.build_epoch || '—' }} · {{device.online ? (device.in_call ? words.talking : device.registered ? words.registered : words.waiting) : words.offlineLabel}}</small>
        <div v-if="device.online && device.resources" class="stats">
          <span>{{ words.temperature }} <b>{{ device.resources.temperature_c == null ? '—' : +device.resources.temperature_c.toFixed(1)+' °C' }}</b></span>
          <span>CPU <b>{{ device.resources.cpu_percent == null ? '—' : Math.round(device.resources.cpu_percent)+'%' }}</b></span>
          <span>{{ words.memory }} <b>{{ usage(device.resources) }}</b></span>
          <span>{{ words.uptime }} <b>{{ age(device.resources.uptime_seconds) }}</b></span>
        </div>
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
</style>
