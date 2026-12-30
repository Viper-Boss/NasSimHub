<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { bindGroup, syncGroup, routeStages, invalidSchedule } from '../../utils/householdCalls'
import { sipText } from '../../i18n/sipMessages'
import SelectControl from '../SelectControl.vue'
import SIPRouteEditor from './SIPRouteEditor.vue'
import { Copy, Network, Phone, Plus, RefreshCw, Save, Trash2 } from '@lucide/vue'
import { readSIPSettings, saveSIPSettings, type SIPConfiguration, type SIPLineRoute, type SIPExtension, type SIPStatus } from '../../api/sip'
import { lineDisplayLabel } from '../../utils/lineIdentity'
import { bootstrapResource, devicesResource, displayModuleLines, lineKey } from '../../state/workspace'

const { locale } = useI18n()
const w = (en: string) => sipText(locale.value, en)
const status = ref<SIPStatus>()
const config = ref<SIPConfiguration>()
const available = ref(false)
const loading = ref(true)
const saving = ref(false)
const error = ref('')
const issued = ref<Record<string, string>>({})
const copied = ref('')
const lineToAdd = ref('')
const lines = computed(() => displayModuleLines(bootstrapResource.data?.lines || [], devicesResource.data))
const options = computed(() => lines.value.map(line => ({
  id: lineKey(line), label: lineDisplayLabel(line)
})))
const remaining = computed(() => options.value.filter(line => !config.value?.lines.some(route => route.line_id === line.id)))
const dirty = computed(() => !!config.value && JSON.stringify(config.value) !== JSON.stringify(status.value?.configuration))
const phoneCount = computed(() => status.value?.endpoints.filter(endpoint => endpoint.state.toLowerCase() === 'online').length || 0)
const stale = ref(false)
const liveError = ref(false)
let refreshing = false
let timer:ReturnType<typeof setInterval> | undefined
let disposed = false

// Poll only operational fields. Never replace a draft or one-time credentials.
async function poll() {
  const previous=status.value
  if(disposed || document.hidden || loading.value || saving.value || refreshing || !previous || stale.value)return
  refreshing=true
  try {
    const { status: next }=await readSIPSettings()
    if(disposed || status.value!==previous || loading.value || saving.value)return
    if(!next){liveError.value=true;return}
    if(next.revision!==previous.revision){
      stale.value=true
      return
    }
    liveError.value=false
    previous.endpoints=next.endpoints||[]
    previous.connected=next.connected
    previous.plans=next.plans
  } catch { if(!disposed && status.value===previous)liveError.value=true }
  finally { refreshing=false }
}
const activityLabels:Record<string,string>={idle:'Idle',busy:'Busy',ringing:'Ringing',talking:'On a call',offline:'Offline'}
function endpoint(number:string) {
  return liveError.value || stale.value ? undefined : status.value?.endpoints.find(e=>e.number===number)
}
function currentPlan(lineID:string) {
  return liveError.value || stale.value ? undefined : status.value?.plans?.find(p=>p.line_id===lineID)
}

function label(id: string) {
  return options.value.find(line => line.id === id)?.label || id
}

function apply(next: SIPStatus) {
  stale.value=false
  liveError.value=false
  const nextConfig = structuredClone(next.configuration)
  nextConfig.extensions ||= []
  nextConfig.lines ||= []
  nextConfig.groups ||= []
  for (const phone of nextConfig.extensions) phone.allowed_lines ||= []
  for (const route of nextConfig.lines) {
    route.ring ||= []
    route.fallback ||= []
  }
  status.value = { ...next, configuration: structuredClone(nextConfig), endpoints: next.endpoints || [] }
  config.value = nextConfig
}

async function load() {
  if (loading.value && status.value) return
  loading.value = true
  error.value = ''
  try {
    const response = await readSIPSettings()
    available.value = response.available
    if (response.status) apply(response.status)
  } catch (reason) {
    error.value = reason instanceof Error ? reason.message : String(reason)
  } finally { loading.value = false }
}

function addPhone() {
  if (!config.value) return
  let number = 201
  while (config.value.extensions.some(phone => phone.number === String(number))) number++
  config.value.extensions.push({ number: String(number), name: '', allowed_lines: [], default_line: '' })
}

function removePhone(number: string) {
  if (!config.value) return
  for(const group of config.value.groups||[])group.members=group.members.filter(n=>n!==number)
  config.value.extensions = config.value.extensions.filter(phone => phone.number !== number)
  for (const route of config.value.lines) {
    route.ring = route.ring.filter(extension => extension !== number)
    route.fallback = route.fallback?.filter(extension => extension !== number)
    for (const rule of route.schedule?.rules || []) {
      if(rule.members)rule.members=rule.members.filter(n=>n!==number)
    }
    ensurePrimary(route)
  }
}

function renamePhone(phone: SIPExtension, event: Event) {
  const number = (event.target as HTMLInputElement).value
  if (!config.value || number === phone.number) return
  // An edited extension number is a new SIP login. A previously issued
  // password cannot be read back, so the server generates a new one.
  for (const route of config.value.lines) {
    route.ring = route.ring.map(value => value === phone.number ? number : value)
    route.fallback = route.fallback?.map(value => value === phone.number ? number : value)
    for (const rule of route.schedule?.rules || []) {
      if(rule.members)rule.members=rule.members.map(n=>n===phone.number?number:n)
    }
  }
  for(const group of config.value.groups||[])group.members=group.members.map(n=>n===phone.number?number:n)
  phone.number = number
  phone.password = ''
}

function ensurePrimary(route: SIPLineRoute) {
  if (!route.ring.length) {
    route.schedule = undefined
    route.fallback = []
    route.allow_transfer = false
    route.no_answer = undefined
  }
}

function moveEarlier(route: SIPLineRoute, index: number) {
  if (index < 1 || index >= route.ring.length) return
  const [phone] = route.ring.splice(index, 1)
  if (phone) route.ring.splice(index - 1, 0, phone)
}

function addLine() {
  if (!config.value || !lineToAdd.value || !remaining.value.some(line => line.id === lineToAdd.value)) return
  let selector = 1
  while (config.value.lines.some(route => route.selector === selector)) selector++
  config.value.lines.push({ line_id: lineToAdd.value, selector, ring: [], fallback: [] })
  lineToAdd.value = ''
}

function removeLine(id: string) {
  if (!config.value) return
  config.value.lines = config.value.lines.filter(route => route.line_id !== id)
  for (const phone of config.value.extensions) {
    phone.allowed_lines = phone.allowed_lines.filter(line => line !== id)
    if (phone.default_line === id) phone.default_line = ''
  }
}

function permissionChanged(phone: SIPExtension) {
  if (phone.default_line && !phone.allowed_lines.includes(phone.default_line)) phone.default_line = ''
}

function rotatePassword(phone: SIPExtension) {
  phone.password = Array.from(crypto.getRandomValues(new Uint8Array(24)), byte => byte.toString(16).padStart(2, '0')).join('')
}

function phoneState(number: string) {
  const snapshot = endpoint(number)
  if (snapshot?.state.toLowerCase() === 'online') return w('Online')
  if (snapshot?.state.toLowerCase() === 'offline') return w('Offline')
  return w('Registration unknown')
}

const groupChoices=computed(()=>[{value:'',label:w('Choose individual extensions')},...(config.value?.groups||[]).map(g=>({value:g.id,label:g.name||w('New group')}))])
const onMiss=computed(()=>[{value:'',label:w('Follow the global assistant')},{value:'manual',label:w('Keep ringing on other devices')},{value:'mailbox',label:w('Send to voicemail')}])
function addGroup(){
 const groups=config.value?.groups
 if(!groups||groups.length>=32)return
 let i=1
 while(groups.some(g=>g.id==='group-'+i))i++
 groups.push({id:'group-'+i,name:w('New group')+' '+i,members:[]})
}
function moveMember(id:string,index:number){
 const group=config.value?.groups?.find(g=>g.id===id)
 if(!config.value||!group||index<1)return
 const [member]=group.members.splice(index,1)
 if(member)group.members.splice(index-1,0,member)
 syncGroup(config.value,id)
}
async function save() {
  if (!config.value || !status.value || saving.value || stale.value || loading.value) return
  if (config.value.lines.some(invalidSchedule)) {
    error.value=w('Check names, times, holiday dates and selected phones.')
    return
  }
  if(config.value.groups?.some(g=>!g.members.length||!g.name.trim())){
    error.value=w('Give each group a name and at least one extension.')
    return
  }
  if (config.value.lines.some(route => route.ring_seconds != null && (!Number.isInteger(route.ring_seconds) || route.ring_seconds < 4 || route.ring_seconds > 30))) {
    error.value = w('Use a ring duration of 4 to 30 whole seconds.')
    return
  }
  saving.value = true
  error.value = ''
  issued.value = {}
  copied.value = ''
  try {
    const response = await saveSIPSettings(status.value.revision, config.value)
    if (response.status) apply(response.status)
    issued.value = response.issued_passwords || {}
  } catch (reason) {
    error.value = reason instanceof Error ? reason.message : String(reason)
  } finally { saving.value = false }
}

async function copyPassword(number: string, password: string) {
  try {
    await navigator.clipboard.writeText(password)
    copied.value = number
  } catch {
    error.value = w('Clipboard unavailable. Copy the password manually.')
  }
}

onMounted(() => {
  void load()
  timer=setInterval(poll,5000)
  document.addEventListener('visibilitychange',poll)
})
onBeforeUnmount(()=>{
  disposed=true
  clearInterval(timer)
  document.removeEventListener('visibilitychange',poll)
})
</script>

<template>
  <section class="sip-panel">
    <header class="sip-header">
      <div class="sip-icon"><Phone :size="26" /></div>
      <div>
        <h2>{{ w('SIP home phone system') }}</h2>
        <p>{{ w('Manage household extensions, SIM routes and incoming ring groups.') }}</p>
      </div>
      <button class="secondary-button sip-refresh" :disabled="loading || saving || dirty" @click="load"><RefreshCw :size="16" />{{ w('Refresh') }}</button>
    </header>
    <p v-if="loading" class="sip-info">{{ w('Loading phone system…') }}</p>
    <p v-if="error" role="alert" class="sip-error">{{ error }}</p>
    <div v-if="!loading && !available" class="sip-card">
      <h3>{{ w('SIP service is not installed') }}</h3>
      <p>{{ w('Install Asterisk on the NAS and enable NasSimHub SIP management.') }}</p>
    </div>
    <template v-if="available && config">
      <div class="sip-metrics">
        <div><Network :size="18" /><small>{{ w('Gateway') }}</small><strong>{{ liveError||stale ? '—' : status?.connected ? w('Connected') : status?.configuration.enabled ? w('Waiting') : w('Disabled') }}</strong></div>
        <div><Phone :size="18" /><small>{{ w('Online extensions') }}</small><strong>{{ liveError||stale ? '—' : phoneCount }} / {{ status?.configuration.extensions.length }}</strong></div>
        <div><Network :size="18" /><small>{{ w('SIM lines') }}</small><strong>{{ status?.configuration.lines.length }}</strong></div>
      </div>
      <p v-if="liveError" role="status" class="sip-info">{{w('Live status unavailable. Retrying…')}}</p>
      <div v-if="stale" class="sip-info" role="status">
        {{w('Another administrator saved new settings. Your draft is unchanged.')}}
        <button class="secondary-button" @click="load">{{w('Discard draft and reload')}}</button>
      </div>
      <div v-if="status?.configuration.extensions.length" class="sip-card">
        <div class="sip-card-title"><h3>{{w('Switchboard')}}</h3><small>{{w('Current configuration · refreshes every 5 s')}}</small></div>
        <div class="sip-directory"><div v-for="e in status.configuration.extensions" :key="e.number">
          <strong>{{e.number}} <span>{{e.name}}</span></strong>
          <small>{{phoneState(e.number)}}</small>
          <span v-if="endpoint(e.number)?.activity && endpoint(e.number)?.activity!=='offline'" class="sip-activity" :data-state="endpoint(e.number)?.activity">
            {{w(activityLabels[endpoint(e.number)?.activity||'']||'Activity unknown')}}
          </span>
          <span v-for="id in endpoint(e.number)?.lines" :key="id" class="sip-line">{{label(id)}}</span>
        </div></div>
      </div>
      <div v-if="Object.keys(issued).length" class="sip-card sip-credentials">
        <h3>{{ w('New extension passwords') }}</h3>
        <p>{{ w('Copy these into your IP phones now. Existing passwords are not displayed later.') }}</p>
        <div v-for="(password, number) in issued" :key="number" class="sip-row">
          <strong>{{ number }}</strong><code>{{ password }}</code>
          <button class="secondary-button" @click="copyPassword(number, password)"><Copy :size="14" />{{ copied === number ? w('Copied') : w('Copy') }}</button>
        </div>
      </div>
      <div class="sip-card">
        <div class="sip-card-title"><h3>{{ w('Service configuration') }}</h3><label class="sip-toggle"><input v-model="config.enabled" type="checkbox" class="ui-check" /> {{ w('Enable SIP') }}</label></div>
        <div class="sip-grid">
          <label>{{ w('NAS LAN IPv4') }}<input v-model="config.listen_ip" placeholder="192.168.1.100" /></label>
          <label>{{ w('SIP port (UDP/TCP)') }}<input v-model.number="config.port" type="number" min="1024" max="65535" /></label>
          <label>{{ w('Allowed phone subnet') }}<input v-model="config.phone_network" placeholder="192.168.1.0/24" /></label>
        </div>
        <p class="sip-info">{{ w('Dial the extension directly for internal calls. Prefix an external number with 9 for the default SIM, or *line selector* to use another permitted SIM.') }}</p>
      </div>
      <div class="sip-card">
        <div class="sip-card-title"><h3>{{ w('Household extensions') }}</h3><button class="secondary-button" :disabled="config.extensions.length >= 64" @click="addPhone"><Plus :size="16" />{{ w('Add extension') }}</button></div>
        <div v-if="!config.extensions.length" class="sip-info">{{ w('Add extensions for the living room, study and bedrooms.') }}</div>
        <article v-for="(phone, index) in config.extensions" :key="index" class="sip-extension">
          <div class="sip-card-title">
            <div class="sip-extension-name"><Phone :size="19" /><strong>{{ phone.number }}</strong><span>{{ phone.name || w('Unnamed extension') }}</span><small>{{ phoneState(phone.number) }}</small></div>
            <button class="icon-button" :aria-label="w('Remove extension')" @click="removePhone(phone.number)"><Trash2 :size="17" /></button>
          </div>
          <div class="sip-grid">
            <label>{{ w('Extension') }}<input :value="phone.number" inputmode="numeric" maxlength="4" @change="renamePhone(phone, $event)" /></label>
            <label>{{ w('Room name') }}<input v-model="phone.name" :placeholder="w('Living room')" /></label>
            <label>{{ w('Default outbound SIM') }}<SelectControl v-model="phone.default_line" :label="w('Default outbound SIM')" :options="[{value: '', label: w('No default outbound')}, ...phone.allowed_lines.map(id => ({value: id, label: label(id)}))]" /></label>
          </div>
          <div class="sip-grid">
            <div><small>{{ w('Allowed outbound SIMs') }}</small><div class="sip-checks"><label v-for="route in config.lines" :key="route.line_id"><input v-model="phone.allowed_lines" :value="route.line_id" type="checkbox" class="ui-check" @change="permissionChanged(phone)" />{{ label(route.line_id) }}</label></div><p v-if="!config.lines.length" class="sip-info">{{ w('Internal only. No SIM routes configured.') }}</p></div>
            <div><small>{{ w('SIP credential') }}</small><div class="sip-row"><input v-model="phone.password" type="password" autocomplete="new-password" :placeholder="w('Keep or generate automatically')" /><button class="secondary-button" @click="rotatePassword(phone)">{{ w('Generate new') }}</button></div></div>
          </div>
        </article>
      </div>
      <div class="sip-card" v-if="config.extensions.length">
        <div class="sip-card-title"><h3>{{w('Intercom and groups')}}</h3>
          <button type="button" class="secondary-button" :disabled="(config.groups?.length||0)>=32" @click="addGroup"><Plus :size="15"/>{{w('New group')}}</button>
        </div>
        <p>{{w('Dial the extension directly for an internal call. No SIM or outside prefix is used.')}}</p>
        <article v-for="group in config.groups" :key="group.id" class="sip-extension">
          <div class="sip-row"><input v-model.trim="group.name" :aria-label="w('Group name')" maxlength="32"/>
            <button class="icon-button" type="button" :disabled="config.lines.some(r=>r.group_id===group.id)" :aria-label="w('Remove group')" @click="config.groups=config.groups?.filter(g=>g!==group)"><Trash2 :size="15"/></button>
          </div>
          <div class="sip-checks"><label v-for="e in config.extensions" :key="e.number">
            <input type="checkbox" class="ui-check" v-model="group.members" :value="e.number" @change="syncGroup(config,group.id)"/>
            {{e.number}} {{e.name}}
          </label></div>
          <div class="sip-checks"><button v-for="(number,index) in group.members" :key="number" type="button" class="secondary-button" :disabled="!index" @click="moveMember(group.id,index)">{{index+1}} · {{number}} ↑</button></div>
          <p>{{ w('Used by') }} · {{ config.lines.filter(r=>r.group_id===group.id).map(r=>label(r.line_id)).join(' / ') || '—' }}</p>
        </article>
      </div>
      <div class="sip-card">
        <div class="sip-card-title"><h3>{{ w('SIM routes and ringing') }}</h3></div>
        <div class="sip-row"><SelectControl v-model="lineToAdd" :label="w('Select a SIM line')" :options="[{value: '', label: w('Select a SIM line')}, ...remaining.map(line => ({value: line.id, label: line.label}))]" /><button class="secondary-button" :disabled="!lineToAdd" @click="addLine"><Plus :size="16" />{{ w('Add line') }}</button></div>
        <article v-for="route in config.lines" :key="route.line_id" class="sip-extension">
          <div class="sip-card-title"><strong>{{ label(route.line_id) }}</strong><button class="icon-button" :aria-label="w('Remove line')" @click="removeLine(route.line_id)"><Trash2 :size="17" /></button></div>
          <div class="sip-grid">
            <label>{{ w('Line selector') }}<input v-model.number="route.selector" type="number" min="1" max="99" /><small>*{{ route.selector }}*{{ w('number') }}</small></label>
            <label>{{ w('Ring duration per stage (seconds)') }}
              <input :value="route.ring_seconds || ''" type="number" min="4" max="30" step="1" :placeholder="w('Auto')" @input="route.ring_seconds = Number(($event.target as HTMLInputElement).value) || undefined" />
            </label>
          </div>
          <SelectControl :model-value="route.group_id||''" :label="w('First group')" :options="groupChoices" @update:model-value="bindGroup(config,route,$event)"/>
          <div class="sip-mode">
            <button v-for="mode in [false, true]" :key="String(mode)" type="button" :aria-pressed="!!route.sequential === mode" @click="route.sequential = mode">{{ mode ? w('Ring in order') : w('Ring together') }}</button>
          </div>
          <div v-if="!route.group_id">
            <small>{{ w('First group') }}</small>
            <div class="sip-checks">
              <label v-for="phone in config.extensions" :key="phone.number">
                <input v-model="route.ring" type="checkbox" class="ui-check" :value="phone.number" :disabled="route.fallback?.includes(phone.number)" @change="ensurePrimary(route)" />
                {{ phone.number }} {{ phone.name }}
              </label>
            </div>
            <p v-if="!config.extensions.length" class="sip-info">{{ w('Add an extension first.') }}</p>
          </div>
          <template v-if="route.ring.length">
            <div v-if="route.sequential && !route.group_id" class="sip-checks">
              <button v-for="(ext, index) in route.ring" :key="ext" type="button" class="secondary-button" :disabled="index === 0" :aria-label="w('Move earlier') + ' ' + ext" @click="moveEarlier(route, index)">{{ index + 1 }} · {{ ext }} {{ index ? '↑' : '' }}</button>
            </div>
            <div>
              <small>{{ w('No answer · ring these extensions together') }}</small>
              <div class="sip-checks">
                <label v-for="phone in config.extensions" :key="phone.number">
                  <input v-model="route.fallback" type="checkbox" class="ui-check" :value="phone.number" :disabled="route.ring.includes(phone.number)" />
                  {{ phone.number }} {{ phone.name }}
                </label>
              </div>
              <p class="sip-info">{{ w('Later groups ring only if the caller is still waiting. Auto shares 30 seconds across stages, with at least 4 seconds each.') }}</p>
            </div>
            <div class="sip-grid"><label>{{w('After the last stage')}}<SelectControl :model-value="route.no_answer||''" :label="w('After the last stage')" :options="onMiss" @update:model-value="route.no_answer=$event" /></label></div>
            <p v-if="route.no_answer==='mailbox'">{{w('Enable voicemail and prepare a greeting in Gateway health. If unavailable, manual answering stays active.')}}</p>
            <small>{{w('Base route before schedule')}}</small>
            <ol class="sip-flow"><li v-for="(stage,i) in routeStages(route)" :key="i">
              <small>{{stage.start}}–{{stage.end}} s</small>
              <b>{{stage.members.map(n=>[n,config?.extensions.find(e=>e.number===n)?.name].filter(Boolean).join(' ')).join(' + ')}}</b>
            </li><li><small>{{w('No answer')}}</small><b>{{onMiss.find(o=>o.value===(route.no_answer||''))?.label}}</b></li></ol>
            <SIPRouteEditor :route="route" :phones="config.extensions" :active="currentPlan(route.line_id)" :running="status?.connected||false"
                :saved="status?.configuration.lines.find(r=>r.line_id===route.line_id)" @change="route.schedule=$event" />
            <label class="sip-toggle"><input v-model="route.allow_transfer" type="checkbox" class="ui-check" />{{ w('Allow transfers during SIM calls') }}</label>
            <p v-if="route.allow_transfer" class="sip-info">{{ w('Private consultation: ***extension#. When answered press # to transfer, or * to return. No confirmation in 60 s returns to the original phone.') }}</p>
            <p v-if="route.allow_transfer" class="sip-info">{{ w('On the desk phone dial **, the extension or six-digit code, then #. Get a code from the active call in the web or iOS client. Keep the desk phone connected until the other device accepts.') }}</p>
          </template>
        </article>
      </div>
      <footer class="sip-footer"><span>{{ w('The phone system must be idle when applying changes.') }}</span><button class="primary-button" :disabled="!dirty || saving || stale" @click="save"><Save :size="16" />{{ saving ? w('Applying…') : w('Save and apply') }}</button></footer>
    </template>
  </section>
</template>

<style scoped>
.sip-directory,.sip-flow{display:flex;flex-wrap:wrap;gap:10px;margin:0;padding:0}
.sip-flow li,.sip-directory>div{display:grid;align-content:center;gap:4px;padding:10px 14px;border-radius:10px;background:var(--accent-soft);overflow-wrap:anywhere;max-width:100%}
.sip-directory>div{flex:1 0 min(140px,100%);border:1px solid var(--border);background:var(--surface)}
.sip-directory strong{font-size:20px;color:var(--accent);font-variant-numeric:tabular-nums}
.sip-directory small,.sip-flow small{color:var(--muted)}
.sip-directory strong span,.sip-line,.sip-card-title small{font-size:13px;color:var(--muted-strong)}
.sip-activity{font-size:13px;font-weight:650;color:var(--muted-strong)}
.sip-activity[data-state="ringing"],.sip-activity[data-state="busy"]{color:var(--warning)}
.sip-activity[data-state="talking"]{color:var(--success)}
.sip-flow li{font-size:13px;border-left:2px solid var(--accent)}
.sip-flow li:last-child{background:var(--surface);border:1px dashed var(--border)}
.sip-panel{display:grid;gap:16px;max-width:1080px;margin:auto}
.sip-header,.sip-card-title,.sip-row,.sip-footer,.sip-extension-name{display:flex;gap:12px;align-items:center}
.sip-header h2,.sip-card h3{margin:0;font-size:17px}
.sip-header p,.sip-card p{color:var(--muted);font-size:12px;margin:5px 0}
.sip-icon{width:50px;height:50px;display:grid;place-items:center;border-radius:15px;color:var(--accent);background:var(--accent-soft);flex:none}
.sip-refresh{margin-left:auto}
.sip-card-title{justify-content:space-between}
.sip-metrics{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:12px}
.sip-metrics>div,.sip-card{border:1px solid var(--border);background:var(--surface);border-radius:14px;padding:16px}
.sip-metrics>div{display:grid;grid-template-columns:auto 1fr;gap:8px;color:var(--accent);align-items:center}
.sip-metrics small,.sip-grid small{color:var(--muted);font-size:12px}
.sip-metrics strong{grid-column:1/-1;color:var(--text);font-size:22px}
.sip-card{display:grid;gap:14px}
.sip-extension{display:grid;gap:12px;padding:14px;border:1px solid var(--border);border-radius:12px}
.sip-extension-name{flex-wrap:wrap;min-width:0;color:var(--accent)}
.sip-extension-name span{font-size:13px;color:var(--text)}
.sip-extension-name small{color:var(--muted);font-size:11px}
.sip-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,200px),1fr));gap:12px}
.sip-grid>label{display:grid;align-content:start;gap:7px;color:var(--muted);font-size:12px}
.sip-panel input:not([type=checkbox]),.sip-panel select{width:100%;min-width:0;border:1px solid var(--border);border-radius:8px;background:var(--input-bg,var(--surface));color:var(--text);padding:8px 10px;min-height:35px}
.sip-mode{display:flex;flex-wrap:wrap;gap:4px;width:fit-content;background:var(--surface);border:1px solid var(--border);border-radius:11px;padding:4px}
.sip-mode button{border-radius:8px;padding:7px 14px;color:var(--muted);font-size:13px}
.sip-mode button[aria-pressed=true]{background:var(--accent-soft);color:var(--accent)}
.sip-extension small{color:var(--muted)}
.sip-checks label:has(input:disabled){opacity:.52}
.sip-checks{display:flex;flex-wrap:wrap;gap:8px 12px;margin-top:8px}
.sip-checks label,.sip-toggle{display:flex;align-items:center;gap:6px;font-size:12px}
.sip-row>select,.sip-row>input{flex:1}
.sip-row code{overflow-wrap:anywhere;word-break:break-all;font-size:12px;flex:1}
.sip-footer{justify-content:space-between;color:var(--muted);font-size:12px}
.sip-info{color:var(--muted);font-size:12px}
.sip-error{color:var(--danger);font-size:13px}
.sip-panel button{display:inline-flex;align-items:center;gap:7px;white-space:nowrap}
.sip-credentials{border-color:var(--accent)}
@media(max-width:560px){.sip-header{align-items:flex-start;flex-wrap:wrap}.sip-refresh{margin-left:0}.sip-metrics{gap:6px}.sip-metrics>div{padding:9px}.sip-metrics strong{font-size:17px}.sip-row,.sip-footer{flex-wrap:wrap}.sip-card{padding:12px}.sip-extension{padding:10px}}
</style>
