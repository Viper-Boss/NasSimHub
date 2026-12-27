<script setup lang="ts">
import { hubWord } from '../i18n/hubTools'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { nodeDataInterface } from '../api/nodeFleet'
import { CardSim, Globe2, History, MapPin, PenLine, Plus, RefreshCw, Search, Server, Trash2, X } from '@lucide/vue'
import { fixtureMode, gateway } from '../api/client'
import { defaults } from '../api/hubOps'
import { getHubData, putHubData } from '../api/hubExtras'
import type { LineSummary } from '../api/types'
import { sessionState } from '../state/session'
import { bootstrapResource, devicesResource, lineLabel, refreshDeviceWorkspace } from '../state/workspace'
import { acquireNodeFleet, nodeFleetState, refreshNodeFleet, releaseNodeFleet } from '../state/nodeFleet'
import { isNodeLine } from '../state/dashboardDevices'
import { isRegisteredNetwork } from '../utils/operatorNetwork'
import { assetLabels } from '../i18n/simAssets'
import {
  assetCalendar, moveProfile, validRouting, saveCard, emptyRecord, emptyStation, localDay, parseCarrierText, scanAssets, sortedReadings,
  validBook, validStation, warnings, keepUntil, dayDelta, renew, validRenewals,
  type AssetBook, type AssetScan, type CarrierReading, type SimRecord, type Station
} from '../utils/simAssets'
import { isLand } from './networkGlobeGeometry'
import OverlayDialog from './OverlayDialog.vue'
import SelectControl from './SelectControl.vue'
import CarrierQuery from './CarrierQuery.vue'

const { locale } = useI18n()
const t = computed(() => assetLabels(locale.value))
const admin = computed(() => sessionState.role === 'admin' && sessionState.status === 'authenticated' ? sessionState.userID : '')
const view = ref<'cards' | 'map'>('cards')
const query = ref('')
const attention = ref(false)
const selected = ref('')
const expanded = ref('')
const limit = ref(25)
const freshBook = (): AssetBook => ({ cards: [], stations: [] })
const freshScan = (): AssetScan => ({ history: new Map(), lastDay: new Map(), partial: false })
const book = ref<AssetBook>(freshBook())
const scan = ref<AssetScan>(freshScan())
const now = ref(new Date())
const calendar = ref(assetCalendar(defaults().zone))
const zoneWarning = ref(false)
const today = computed(() => localDay(now.value, calendar.value))
const scanned = ref('')
const revision = ref(0)
const loading = ref(false)
const scanning = ref(false)
const bookError = ref(false)
const gatewayError = ref(false)
const nodeError = computed(() => !fixtureMode && (!!nodeFleetState.error || ['forbidden', 'error'].includes(nodeFleetState.status)))
const hostReady = computed(() => !gatewayError.value && !bootstrapResource.error && bootstrapResource.status === 'ready')
const fleetReady = computed(() => !fixtureMode && nodeFleetState.status === 'ready' && !nodeError.value)
const draft = ref<SimRecord | null>(null)
const stationDraft = ref<Station | null>(null)
const note = ref('')
const balance = ref<number | null>(null)
const gb = ref<number | null>(null)
const minutes=ref<number|null>(null),sms=ref<number|null>(null),bill=ref<number|null>(null)
const month = ref('')
const confirmRemove = ref(false)
const saving = ref(false)
const failure = ref('')
const editable = computed(() => !!admin.value && !loading.value && !bookError.value && !saving.value)
const isNew = ref(false)
let generation = 0

async function reload(force = true) {
  if (!admin.value || loading.value || scanning.value || saving.value) return
  const token = ++generation
  const stale = () => token !== generation
  loading.value = true
  scanning.value = true
  bookError.value = false
  gatewayError.value = false
  now.value = new Date()
  if (!fixtureMode && force) void refreshNodeFleet()
  const deviceTask = refreshDeviceWorkspace().catch(() => { if (!stale()) gatewayError.value = true })
  try {
    const [data, ops] = await Promise.all([
      getHubData<AssetBook>('sim-assets', freshBook()),
      getHubData('ops', { zone: defaults().zone }).catch(() => null)
    ])
    if (stale()) return
    if (!validBook(data.value)) throw new Error('Invalid asset data')
    try {
      calendar.value = assetCalendar(ops?.value.zone ?? '')
      zoneWarning.value = false
    } catch {
      calendar.value = assetCalendar(defaults().zone)
      zoneWarning.value = true
    }
    if (!month.value) month.value = today.value.slice(0,7)
    book.value = data.value
    revision.value = data.revision
  } catch {
    if (!stale()) {
      book.value = freshBook()
      bookError.value = true
    }
  }
  await deviceTask
  if (stale()) return
  loading.value = false
  const result = await scanAssets(gateway, stale, calendar.value)
  if (stale()) return
  scan.value = result
  scanned.value = new Date().toISOString()
  scanning.value = false
}

watch(admin, (user, _, onCleanup) => {
  ++generation
  book.value = freshBook()
  scan.value = freshScan()
  scanned.value = ''
  revision.value = 0
  saving.value = loading.value = scanning.value = false
  close()
  month.value = ''
  calendar.value = assetCalendar(defaults().zone)
  zoneWarning.value = false
  query.value = selected.value = expanded.value = ''
  if (!user) return
  if (!fixtureMode) acquireNodeFleet()
  const timer = window.setInterval(() => { now.value = new Date() }, 60000)
  onCleanup(() => {
    ++generation
    window.clearInterval(timer)
    if (!fixtureMode) releaseNodeFleet()
  })
  void reload(false)
}, { immediate: true })

const nodes = computed(() => fixtureMode ? [] : nodeFleetState.nodes.filter(n => !n.revoked))
const active = computed(() => new Map((bootstrapResource.data?.lines || []).filter(line => !line.module_only).map(line => [line.id, line])))
function stationFor(line: LineSummary) {
  const node = nodes.value.find(n => (n.line_endpoint_id && n.line_endpoint_id === line.id) || n.node_id === line.device_imei)
  return node ? 'node:' + node.node_id : isNodeLine(line) ? '' : 'host'
}
const stations = computed(() => {
  const profiles = new Map(book.value.stations.map(s => [s.id, s]))
  const modules = devicesResource.data.filter(d => d.present && !d.imei.startsWith('NSH-') && !nodes.value.some(n => n.node_id === d.imei))
  const host = {
    id: 'host', title: window.location.hostname || t.value.host, type: t.value.host, last: '',
    detail: devicesResource.status === 'ready' && !devicesResource.error && !gatewayError.value
      ? t.value.module + ' ' + modules.length + (modules.length ? ' · ' + modules.map(d => d.name || d.model).filter(Boolean).join(' / ') : '') : '',
    state: hostReady.value ? t.value.connected : t.value.unknown, live: hostReady.value
  }
  const list = [host, ...nodes.value.map(n => ({
    id: 'node:' + n.node_id, title: n.display_name || n.node_id, type: t.value.remote, last: n.last_seen_at,
    detail: [n.model || n.platform, n.transport, n.operator].filter(Boolean).join(' · '),
    state: fleetReady.value ? n.online ? t.value.connected : t.value.disconnected : t.value.unknown,
    live: fleetReady.value && n.online
  }))]
  for (const profile of book.value.stations) {
    if (!list.some(s => s.id === profile.id)) list.push({
      id: profile.id, title: profile.name, type: t.value.manual, last: '', detail: '', state: t.value.notLive, live: false
    })
  }
  return list.map(s => {
    const profile = profiles.get(s.id) || emptyStation(s.id)
    return { ...s, profile, name: profile.name || s.title }
  })
})
// Only draw a link when both positions and a live pairing are known.
const paths = computed(() => {
  const home=mapped.value.find(s=>s.id==='host' && s.live)
  if (!home) return []
  const x=180+Number(home.profile.lon), y=90-Number(home.profile.lat)
  return mapped.value.filter(s=>s.live && s.id.startsWith('node:')).flatMap(s=>{
    const tx=180+Number(s.profile.lon), ty=90-Number(s.profile.lat)
    const dx=(tx-x+540)%360-180
    if (Math.hypot(dx,ty-y)<1) return []
    const mid=Math.max(2,Math.min(178,(y+ty)/2-Math.min(46,Math.hypot(dx,ty-y)*.27)))
    return [-360,0,360].map(offset=>({
      id:s.id+':'+offset,
      d:'M '+(x+offset)+' '+y+' Q '+(x+dx/2+offset)+' '+mid+' '+(x+dx+offset)+' '+ty
    }))
  })
})
function stationSpeed(id:string){
  const item=nodes.value.find(n=>n.online && 'node:'+n.node_id===id)
  const link=item?.resources && nodeDataInterface(item.resources.interfaces ?? [])
  if (!link || (link.rx_bytes_per_second==null && link.tx_bytes_per_second==null)) return ''
  const speed=(n:number|null)=>n==null?'—':(n/1024).toFixed(1)+' KiB/s'
  return '↓ '+speed(link.rx_bytes_per_second)+' · ↑ '+speed(link.tx_bytes_per_second)
}
const stationOptions = computed(() => [
  { value: '', label: t.value.unbound },
  ...stations.value.map(s => ({ value: s.id, label: s.name }))
])
const rows = computed(() => {
  const lines = new Map<string, LineSummary>()
  for (const line of [...(bootstrapResource.data?.line_catalog || []), ...active.value.values()]) {
    if (!line.module_only) lines.set('line:' + line.id, line)
  }
  const cards = new Map(book.value.cards.map(card => [card.id, card]))
  for (const id of lines.keys()) if (!cards.has(id)) cards.set(id, emptyRecord(id))
  return [...cards.values()].map(card => {
    const line = lines.get(card.id)
    const auto = !isManual(card.id)
    const lineID = auto ? card.id.slice(5) : ''
    const stationID = line ? stationFor(line) : card.station
    const station = stations.value.find(s => s.id === stationID)
    const current = active.value.has(lineID)
    const node = line && isNodeLine(line) && !fixtureMode
    const known = hostReady.value && (!node || (fleetReady.value && station?.live))
    const online = !!(line && known && current && isRegisteredNetwork(line))
    const state = !auto ? t.value.manual : !hostReady.value ? t.value.unknown : !current ? t.value.detached :
      !known ? t.value.unknown : online ? t.value.online : line?.registration_state_known ? t.value.inactive : t.value.unknown
    const readings = sortedReadings(card, scan.value.history.get(lineID) || [])
    const money = readings.find(r => r.balance !== undefined)
    const data = readings.find(r => r.gb !== undefined)
    const quota = line?.quota
    const remaining = data?.gb ?? (quota && quota.data_total > 0 && quota.data_used >= 0
      ? Math.max(0, quota.data_total - quota.data_used) : undefined)
    const last = [card.lastUse, scan.value.lastDay.get(lineID) || ''].sort().pop() || ''
    const alerts = warnings(card, money?.balance, auto && (scanning.value || scan.value.partial) ? '' : last, today.value)
    const name = card.name || (line ? lineLabel(line) : t.value.detached + ' · ' + card.id.slice(-4))
    const carrier = card.carrier || line?.home_operator_name || line?.operator || line?.serving_operator_name || ''
    const suffix = card.phone?.trim() || line?.phone_number?.trim() || ''
    const subtitle = [suffix && '•••• ' + suffix.slice(-4), carrier, card.plan, card.tag,card.origin].filter(Boolean).join(' · ')
    const monthly=readings.find(r=>r.bill!=null && localDay(new Date(r.at), calendar.value).slice(0,7)===month.value)
    const activity=scan.value.activity?.get(lineID)
    const topup=[card.lastTopUp||'',activity?.topup||''].sort().pop()
    return { card, name, subtitle, activity, topup, stationID, station, alerts, money, data, last, readings, remaining, online, state,
      minutes:readings.find(r=>r.minutes!=null)?.minutes,sms:readings.find(r=>r.sms!=null)?.sms,monthly }
  }).sort((a, b) => b.alerts.length - a.alerts.length || a.name.localeCompare(b.name, locale.value))
})
const totals=computed(()=>{
  const paid=rows.value.filter(r=>r.monthly)
  const fixed=rows.value.filter(r=>r.card.monthlyFee!=null)
  return {fee:fixed.length?fixed.reduce((v,r)=>v+(r.card.monthlyFee??0),0):undefined, count:paid.length,bill:paid.length?paid.reduce((v,r)=>v+(r.monthly?.bill??0),0):undefined}
})
const alerted = computed(() => rows.value.filter(r => r.alerts.length))
const visible = computed(() => (attention.value ? alerted.value : rows.value)
  .filter(r => [r.name, r.subtitle, r.station?.name,r.card.phone,r.card.note].join(' ').toLowerCase().includes(query.value.trim().toLowerCase())))
const mapped = computed(() => stations.value.filter(s => s.profile.lat !== null && s.profile.lon !== null))
const landPath = computed(() => {
  let path = ''
  for (let lat = -84; lat < 84; lat += 2) {
    for (let lon = -179; lon < 180; lon += 2) {
      if (isLand({ lat, lon })) path += 'M' + (lon + 180) + ' ' + (90 - lat) + 'h0.1'
    }
  }
  return path
})
function isManual(id: string) { return id.startsWith('manual:') }
function newID() { return 'manual:' + crypto.getRandomValues(new Uint32Array(4)).join('-') }
function stamp(value: string) {
  const date = new Date(value)
  return Number.isFinite(date.getTime()) ? date.toLocaleString(locale.value, { dateStyle: 'short', timeStyle: 'short', timeZone: calendar.value.resolvedOptions().timeZone }) : '—'
}
function amountLabel(value?: number) { return value === undefined ? '—' : '¥' + value.toFixed(2) }
function dataLabel(value?: number) {
  if (value === undefined) return '—'
  if (value === 0 || value >= 1) return Number(value.toFixed(3)) + ' GB'
  return value < 1 / 1024 ? Math.round(value * 1048576) + ' KB' : Number((value * 1024).toFixed(2)) + ' MB'
}
function source(row: CarrierReading) { return row.source === 'manual' ? t.value.manual : row.source }
function numeric(event: Event) {
  const value = (event.target as HTMLInputElement).valueAsNumber
  return Number.isFinite(value) ? value : null
}
const destination = ref('')
const agreed = ref(false)
const options = computed(()=>[{value:'',label:t.value.none},...Array.from(active.value)
  .filter(([id])=>'line:'+id!==draft.value?.id).map(([id,line])=>({value:id,label:lineLabel(line)}))])
const editIdentity=computed(()=>{
  if(!draft.value)return ''
  const line=active.value.get(draft.value.id.slice(5))
  return line?lineLabel(line):draft.value.phone||draft.value.name
})
const moveOptions = computed(() => options.value.filter(option => {
  if (!option.value) return true
  const line = active.value.get(option.value)
  return !!line && !!line.capabilities?.sim && !line.emergency_only &&
    ['registered', 'connecting', 'connected', 'disconnecting'].includes(line.state ?? '') &&
    !book.value.cards.some(card => card.id === 'line:' + option.value)
}))
const movable=computed(()=>!!draft.value && existing.value && !active.value.has(draft.value.id.slice(5)) && moveOptions.value.length>1)
watch(destination,()=>{ agreed.value=false })
function edit(card?: SimRecord) {
  destination.value=''
  agreed.value=false
  renewalStart.value = today.value
  isNew.value = !card
  draft.value = card ? { ...card, history: card.history.slice() } : emptyRecord(newID())
}
function editStation(profile?: Station, name = '') {
  isNew.value = !profile
  stationDraft.value = profile ? { ...profile, name: profile.name || name } : emptyStation(newID())
}
const title = computed(() => draft.value ? isNew.value ? t.value.add : t.value.edit : isNew.value ? t.value.addStation : t.value.stationEdit)
const renewalStart = ref('')
const existing = computed(() => draft.value ? book.value.cards.some(c => c.id === draft.value?.id) : book.value.stations.some(s => s.id === stationDraft.value?.id))
function close() {
  if (saving.value) return
  draft.value = stationDraft.value = null
  confirmRemove.value = false
  note.value = failure.value = ''
  balance.value = gb.value = minutes.value = sms.value = bill.value = null
}
function extract() {
  const result = parseCarrierText(note.value)
  failure.value = result ? '' : t.value.invalid
  balance.value = result?.balance ?? null
  gb.value = result?.gb ?? null
  minutes.value=result?.minutes??null
  sms.value=result?.sms??null
  bill.value=result?.bill??null
}
async function save(remove = false) {
  if (!editable.value) return
  failure.value = ''
  const card = draft.value
  const point = stationDraft.value
  const next = { ...book.value }
  if (card) {
    if (remove) next.cards = next.cards.filter(item => item.id !== card.id)
    if (!remove) {
      if (isManual(card.id) && !card.name.trim()) { failure.value = t.value.invalidName; return }
      if (card.keepDays != null && !card.renewals?.length && renewalStart.value <= today.value) renew(card, renewalStart.value)
      if (!validRenewals(card)) { failure.value = t.value.keepError; return }
      const history = card.history.slice()
      if(!validRouting(card)){failure.value=t.value.badRoute;return}
      if(!validBook({cards:[card],stations:[]})){failure.value=hubWord('k180');return}
      if ([balance,gb,minutes,sms,bill].some(v=>v.value!==null)) {
        if (history.length >= 100) { failure.value = t.value.limit; return }
        history.unshift({ at: new Date().toISOString(), balance: balance.value ?? undefined, gb: gb.value ?? undefined, minutes: minutes.value??undefined,sms:sms.value??undefined,bill:bill.value??undefined })
      }
      const changed={ ...card, name:card.name.trim(), history }
      if (destination.value) {
        const result=movable.value && hostReady.value && moveProfile(book.value,changed,'line:'+destination.value,new Set([...active.value.keys()].map(id=>'line:'+id)),agreed.value)
        if(!result){failure.value=t.value.moveFail;return}
        next.cards=result.cards
      } else next.cards=saveCard(next.cards,changed)
    }
  } else if (point) {
    next.stations = next.stations.filter(item => item.id !== point.id)
    if (!remove) {
      if (!validStation(point)) { failure.value = t.value.invalidCoords; return }
      if (!point.name.trim()) { failure.value = t.value.invalidName; return }
      next.stations.push({ ...point, name: point.name.trim() })
    } else if (next.cards.some(item => item.station === point.id)) { failure.value = t.value.inUse; return }
  } else return
  const token = generation
  saving.value = true
  try {
    const result = card && destination.value && !remove
      ? await putHubData<AssetBook>('sim-assets', next, revision.value, {source:card.id,target:'line:'+destination.value,confirmed:agreed.value})
      : await putHubData<AssetBook>('sim-assets', next, revision.value)
    if (token !== generation) return
    if (!validBook(result.value)) throw new Error('Invalid asset data')
    book.value = result.value
    revision.value = result.revision
    if(card&&destination.value)void refreshDeviceWorkspace().catch(()=>undefined)
    saving.value = false
    close()
  } catch {
    if (token === generation) {
      saving.value = false
      failure.value = t.value.saveError
    }
  }
}
</script>

<template>
  <div v-if="!admin" class="sim-caption">{{ t.admin }}</div>
  <section v-else class="sim-center">
    <header class="sim-toolbar">
      <div class="sim-tabs">
        <button :aria-pressed="view === 'cards'" @click="view = 'cards'"><CardSim :size="16" />{{ t.cards }}</button>
        <button :aria-pressed="view === 'map'" @click="view = 'map'"><Globe2 :size="16" />{{ t.map }}</button>
      </div>
      <div class="sim-actions">
        <button class="icon-button" :title="t.refresh" :aria-label="t.refresh" :disabled="loading || scanning || saving" @click="reload()"><RefreshCw :size="16" /></button>
        <button class="primary-button" :disabled="!editable" @click="view === 'cards' ? edit() : editStation()"><Plus :size="15" />{{ view === 'cards' ? t.add : t.addStation }}</button>
      </div>
    </header>
    <p v-if="fixtureMode" class="sim-caption">{{ t.fixture }}</p>
    <p v-if="zoneWarning" role="alert" class="sim-issue">{{ t.zoneFallback }} · {{ calendar.resolvedOptions().timeZone }}</p>
    <p v-if="bookError" role="alert" class="sim-issue">{{ t.bookError }}</p>
    <p v-if="gatewayError || bootstrapResource.error || devicesResource.error || nodeError" role="alert" class="sim-issue">{{ t.networkError }}</p>
    <p v-if="loading" class="sim-caption" role="status">{{ t.loading }}</p>
    <template v-else-if="view === 'cards'">
      <div class="sim-stats">
        <div><small>{{ t.total }}</small><strong>{{ rows.length }}</strong></div>
        <div><small>{{ t.online }}</small><strong>{{ hostReady ? rows.filter(r => r.online).length : '—' }}</strong></div>
        <div><small>{{ t.alerts }}</small><strong :class="{ caution: alerted.length }">{{ alerted.length }}</strong></div>
      </div>
      <div class="sim-spend">
        <label>{{hubWord('k183')}} <input type="month" v-model="month"></label>
        <span>{{hubWord('k184')}} <b>{{amountLabel(totals.fee)}}</b></span>
        <span>{{hubWord('k185')}} <b>{{amountLabel(totals.bill)}}</b> · {{totals.count}} {{hubWord('k186')}}</span>
        <small>{{hubWord('k187')}}</small>
      </div>
      <div v-if="alerted.length" class="sim-notices" role="status">
        <button v-for="row in alerted.slice(0, 3)" :key="row.card.id" @click="query = row.name; attention = true; expanded = row.card.id">
          <strong>{{ row.name }}</strong>
          <span v-for="alert in row.alerts" :key="alert">{{ t[alert] }}
            {{ alert === 'low' ? amountLabel(row.money?.balance) : alert === 'idle' ? row.last : alert.startsWith('keep') ? keepUntil(row.card) : row.card.expires }}
          </span>
        </button>
        <button v-if="alerted.length > 3" @click="query = ''; attention = true">{{ t.all }} · {{ alerted.length }}</button>
      </div>
      <div class="sim-toolbar">
        <label class="sim-query"><Search :size="16" /><input v-model="query" type="search" :aria-label="t.search" :placeholder="t.search" /></label>
        <div class="sim-tabs">
          <button :aria-pressed="!attention" @click="attention = false">{{ t.all }}</button>
          <button :aria-pressed="attention" @click="attention = true">{{ t.alerts }}</button>
        </div>
      </div>
      <p v-if="scanning" role="status" class="sim-caption">{{ t.scan }}</p>
      <p v-else-if="scan.partial" class="sim-issue" role="status">{{ t.partial }}</p>
      <p v-if="!visible.length" class="sim-blank">{{ rows.length ? t.nothing : t.noCards }}</p>
      <article v-for="row in visible.slice(0, limit)" :key="row.card.id" class="sim-tile">
        <div class="sim-extra">
          <span>{{hubWord('k188')}} <b>{{ row.minutes==null?'—':row.minutes+hubWord('k181') }}</b></span>
          <span>{{hubWord('k189')}} <b>{{ row.sms==null?'—':row.sms+hubWord('k182') }}</b></span>
          <span>{{hubWord('k190')}} {{amountLabel(row.card.monthlyFee??undefined)}}</span>
          <span>{{hubWord('k191')}} {{amountLabel(row.monthly?.bill)}}</span>
          <span v-if="row.card.manualCalls">{{hubWord('k192')}}</span><span v-if="row.card.pauseForward">{{hubWord('k193')}}</span>
          <span v-if="row.card.quietStart!=null">{{hubWord('k194')}} {{row.card.quietStart}}{{hubWord('k195')}} {{row.card.quietEnd}}:00</span>
        </div>
        <div class="sim-summary">
          <div class="sim-name">
            <div><strong>{{ row.name }}</strong><span class="sim-pill" :class="{ live: row.online }">{{ row.state }}</span></div>
            <small v-if="row.subtitle">{{ row.subtitle }}</small>
            <small v-if="row.card.note">{{row.card.note}}</small>
            <small v-if="row.station">{{ row.station.name }}</small>
          </div>
          <div class="sim-number">
            <small>{{ t.balance }}</small><b>{{ amountLabel(row.money?.balance) }}</b>
            <small v-if="row.money">{{ source(row.money) }} · {{ stamp(row.money.at) }}</small>
          </div>
          <div class="sim-number">
            <small>{{ t.remaining }}</small><b>{{ dataLabel(row.remaining) }}</b>
            <small v-if="row.data">{{ source(row.data) }} · {{ stamp(row.data.at) }}</small>
            <small v-else-if="row.remaining !== undefined">{{ t.quota }}</small>
          </div>
          <div class="sim-actions">
            <button class="icon-button" :title="t.edit" :aria-label="t.edit + ' ' + row.name" :disabled="!editable" @click="edit(row.card)"><PenLine :size="16" /></button>
          </div>
        </div>
        <footer class="sim-meta">
          <small v-if="keepUntil(row.card)">{{ t.keep }} · {{ keepUntil(row.card) }} · {{ t.left }} {{ Math.max(0,dayDelta(keepUntil(row.card),today)) }}</small>
          <small>{{ t.last }} {{ row.last || '—' }}</small>
          <small v-if="row.activity?.call">{{t.callAt}} {{row.activity.call}}</small>
          <small v-if="row.activity?.sms">{{t.smsAt}} {{row.activity.sms}}</small>
          <small v-if="row.topup">{{t.topUp}} {{row.topup}}</small>
          <small>{{ t.expires }} {{ row.card.expires || '—' }}</small>
          <span v-for="alert in row.alerts" :key="alert" class="sim-pill caution">{{ t[alert] }}</span>
          <button class="sim-link" :aria-expanded="expanded === row.card.id" @click="expanded = expanded === row.card.id ? '' : row.card.id">
            <History :size="14" />{{ t.history }} · {{ row.readings.length }}
          </button>
        </footer>
        <CarrierQuery v-if="expanded === row.card.id && row.card.id.startsWith('line:') && !fixtureMode" :line="row.card.id.slice(5)" @received="reload(false)" />
        <div v-if="expanded === row.card.id" class="sim-table">
          <p v-if="!row.readings.length" class="sim-caption">{{ t.noHistory }}</p>
          <table v-else>
            <thead><tr><th>{{ t.recorded }}</th><th>{{ t.source }}</th><th>{{ t.balance }}</th><th>{{ t.remaining }}</th><th>{{hubWord('k196')}}</th><th>{{hubWord('k197')}}</th></tr></thead>
            <tbody>
              <tr v-for="(entry, i) in row.readings" :key="i"><td>{{ stamp(entry.at) }}</td><td>{{ source(entry) }}</td><td>{{ amountLabel(entry.balance) }}</td><td>{{ dataLabel(entry.gb) }}</td><td>{{entry.minutes??'—'}} / {{entry.sms??'—'}}</td><td>{{amountLabel(entry.bill)}}</td></tr>
            </tbody>
          </table>
        </div>
      </article>
      <button v-if="visible.length > limit" class="secondary-button" @click="limit += 25">{{ t.more }}</button>
      <p class="sim-caption">{{ t.scope }} <span v-if="scanned">{{ t.update }} · {{ stamp(scanned) }}</span></p>
    </template>
    <template v-else>
      <div class="sim-world">
        <svg viewBox="0 0 360 180" aria-hidden="true">
          <path v-for="path in paths" :key="path.id" :d="path.d" class="live-path"/>
          <path :d="landPath" stroke="currentColor" stroke-linecap="round" stroke-width="1.25" fill="none" />
        </svg>
        <button v-for="station in mapped" :key="station.id" class="sim-pin" :title="station.name" :aria-label="station.name"
          :aria-pressed="selected === station.id" :style="{ left: ((station.profile.lon ?? 0) + 180) / 3.6 + '%', top: (90 - (station.profile.lat ?? 0)) / 1.8 + '%' }"
          @click="selected = selected === station.id ? '' : station.id"><MapPin :size="18" /></button>
        <span v-if="!mapped.length" class="sim-empty">{{ t.noPoints }}</span>
      </div>
      <div class="sim-toolbar">
        <strong>{{ t.stations }} · {{ stations.length }}</strong>
        <small>{{ t.mapped }} · {{ mapped.length }}</small>
      </div>
      <div class="sim-grid">
        <article v-for="s in stations" :key="s.id" class="sim-tile" :class="{ chosen: selected === s.id }">
          <div class="sim-toolbar">
            <div class="sim-actions"><Server :size="17" /><strong>{{ s.name }}</strong></div>
            <button class="icon-button" :aria-label="t.stationEdit + ' ' + s.name" :title="t.stationEdit" :disabled="!editable" @click="editStation(s.profile, s.name)"><PenLine :size="16" /></button>
          </div>
          <div class="sim-actions">
            <span class="sim-pill" :class="{ live: s.live }">{{ s.state }}</span>
            <small>{{ s.type }} · {{ t.lines }} {{ rows.filter(r => r.stationID === s.id).length }}</small>
          </div>
          <small v-if="s.detail">{{ s.detail }}</small>
          <small v-if="stationSpeed(s.id)">{{stationSpeed(s.id)}}</small>
          <RouterLink v-if="s.id==='host' || s.id.startsWith('node:')" class="sim-link" :to="s.id==='host'?'/devices':'/devices/node-pairing'">{{s.id==='host'?t.host:t.remote}} ↗</RouterLink>
          <small v-if="s.last">{{ t.received }} · {{ stamp(s.last) }}</small>
          <small v-if="s.profile.place">{{ s.profile.place }}</small>
          <button v-if="s.profile.lat !== null && s.profile.lon !== null" class="sim-link" :aria-pressed="selected === s.id" @click="selected = selected === s.id ? '' : s.id">
            <MapPin :size="15" />{{ s.profile.lat }}°, {{ s.profile.lon }}°
          </button>
        </article>
      </div>
      <p class="sim-caption">{{ t.mapCaption }}</p>
    </template>
    <OverlayDialog size="large" :open="!!(draft || stationDraft)" :label="title" :close-on-backdrop="false" @close="close">
      <form class="sim-form" @submit.prevent="save()">
        <header class="sim-toolbar">
          <div class="edit-title"><strong>{{ title }}</strong><small v-if="editIdentity">{{editIdentity}}</small></div>
          <button class="icon-button" type="button" :disabled="saving" :aria-label="t.close" @click="close"><X :size="17" /></button>
        </header>
        <div class="sim-fields">
          <fieldset :disabled="saving">
            <template v-if="draft">
              <strong class="span-all edit-section">{{t.personalInfo}}</strong>
              <label>{{ t.label }}<input v-model.trim="draft.name" data-overlay-initial maxlength="64" :required="isManual(draft.id)" /></label>
              <label>{{ t.carrier }}<input v-model.trim="draft.carrier" maxlength="48" /></label>
              <label>{{t.phone}}<input v-model.trim="draft.phone" type="tel" maxlength="26" :placeholder="active.get(draft.id.slice(5))?.phone_number" /></label>
              <label>{{t.origin}}<input v-model.trim="draft.origin" maxlength="96" /></label>
              <label class="span-all">{{t.notes}}<input v-model.trim="draft.note" maxlength="256" /></label>
              <template v-if="movable">
                <div class="span-all"><small>{{t.move}}</small><SelectControl v-model="destination" :options="moveOptions" :label="t.move" /></div>
                <small class="span-all">{{t.moveHint}}</small>
                <label v-if="destination" class="span-all"><input type="checkbox" class="ui-check" v-model="agreed" required /> {{t.confirmMove}}</label>
              </template>
              <strong class="span-all edit-section">{{t.planInfo}}</strong>
              <label>{{ t.plan }}<input v-model.trim="draft.plan" maxlength="80" /></label>
              <label>{{hubWord('k198')}}<input type="number" min="0" step="0.01" :value="draft.monthlyFee??''" @input="draft.monthlyFee=numeric($event)" /></label>
              <label>{{ t.tag }}<input v-model.trim="draft.tag" maxlength="100" /></label>
              <div v-if="isManual(draft.id)" class="span-all">
                <small>{{ t.station }}</small>
                <SelectControl v-model="draft.station" :options="stationOptions" :label="t.station" :disabled="saving" />
              </div>
              <label>{{ t.expires }}<input v-model="draft.expires" type="date" /></label>
              <label>{{t.topUp}}<input v-model="draft.lastTopUp" type="date" :max="today" /></label>
              <small>{{t.topUpHint}}</small>
              <template v-if="!isManual(draft.id)">
                <strong class="span-all edit-section">{{t.accessSettings}}</strong>
                <label><input class="ui-check" type="checkbox" v-model="draft.manualCalls"/> {{hubWord('k199')}}</label>
                <label><input class="ui-check" type="checkbox" v-model="draft.pauseForward"/> {{hubWord('k200')}}</label>
                <label>{{hubWord('k201')}}<input type="number" min="0" max="23" :value="draft.quietStart??''" @input="draft.quietStart=numeric($event)"/></label>
                <label>{{hubWord('k202')}}<input type="number" min="0" max="23" :value="draft.quietEnd??''" @input="draft.quietEnd=numeric($event)"/></label>
                <small class="span-all">{{hubWord('k203')}}</small>
              </template>
              <template v-if="!isManual(draft.id)">
                <strong class="span-all edit-section">{{t.manageRoute}}</strong>
                <label>{{t.prefixes}}<input v-model.trim="draft.preferredPrefixes" maxlength="180" placeholder="+86, 021" /></label>
                <div><small>{{t.backup}}</small><SelectControl :model-value="draft.backupLine||''" @update:model-value="draft.backupLine=$event" :options="options" :label="t.backup" /></div>
                <label>{{t.preferFrom}}<input type="number" min="0" max="23" :value="draft.routeFrom??''" @input="draft.routeFrom=numeric($event)" /></label>
                <label>{{t.preferTo}}<input type="number" min="0" max="23" :value="draft.routeTo??''" @input="draft.routeTo=numeric($event)" /></label>
                <label class="span-all"><input type="checkbox" class="ui-check" v-model="draft.preferHomeCarrier" /> {{t.preferHomeCarrier}}</label>
                <small class="span-all">{{t.routeHint}}</small>
                <label><input class="ui-check" type="checkbox" v-model="draft.blockRoamingCalls" /> {{t.blockCalls}}</label>
                <label><input class="ui-check" type="checkbox" v-model="draft.blockRoamingSMS" /> {{t.blockSMS}}</label>
                <small class="span-all">{{t.roamHint}}</small>
              </template>
              <strong class="span-all edit-section">{{t.usageReminder}}</strong>
              <label>{{ t.manualUse }}<input v-model="draft.lastUse" type="date" :max="today" /></label>
              <label>{{ t.threshold }}<input type="number" min="0" step="0.01" :value="draft.threshold ?? ''" @input="draft.threshold = numeric($event)" /></label>
              <label>{{ t.idleDays }}<input type="number" min="1" max="36500" :value="draft.idleDays ?? ''" @input="draft.idleDays = numeric($event)" /></label>
              <small class="span-all">{{ t.options }}</small>
              <strong class="span-all edit-section">{{ t.keep }} · {{ calendar.resolvedOptions().timeZone }}</strong>
              <label>{{ t.cycle }}<input type="number" min="1" max="3650" :value="draft.keepDays ?? ''" @input="draft.keepDays = numeric($event)" /></label>
              <label v-if="!draft.renewals?.length">{{ t.resetAt }}<input v-model="renewalStart" type="date" :max="today" :required="!!draft.keepDays" /></label>
              <button v-else class="sim-link" type="button" :disabled="!draft.keepDays || draft.renewals[0] === today" @click="renew(draft, today)">{{ t.restart }}</button>
              <small class="span-all">{{ t.keepHelp }}</small>
              <small v-if="draft.renewals?.length" class="span-all">{{ t.resets }} · {{ draft.renewals.join(' · ') }}</small>
              <div class="sim-toolbar span-all">
                <strong>{{ t.invoice }}</strong>
                <button class="sim-link" type="button" :disabled="!note" data-capture-reading @click="extract">{{ t.capture }}</button>
              </div>
              <textarea v-model="note" class="span-all" :aria-label="t.paste" :placeholder="t.paste" rows="2" maxlength="8192" />
              <label>{{ t.balance }} (¥)<input type="number" step="any" :value="balance ?? ''" @input="balance = numeric($event)" /></label>
              <label>{{ t.remaining }} (GB)<input type="number" min="0" step="any" :value="gb ?? ''" @input="gb = numeric($event)" /></label>
              <label>{{hubWord('k204')}}<input type="number" min="0" :value="minutes??''" @input="minutes=numeric($event)" /></label>
              <label>{{hubWord('k205')}}<input type="number" min="0" :value="sms??''" @input="sms=numeric($event)"/></label>
              <label>{{hubWord('k206')}}<input type="number" min="0" step="0.01" :value="bill??''" @input="bill=numeric($event)"/></label>
              <div v-if="draft.history.length" class="sim-table span-all">
                <div v-for="(entry, i) in draft.history" :key="i" class="sim-toolbar">
                  <small>{{ stamp(entry.at) }} · {{ amountLabel(entry.balance) }} · {{ dataLabel(entry.gb) }}</small>
                  <button class="icon-button" :aria-label="t.deleteEntry" :title="t.deleteEntry" type="button" @click="draft.history.splice(i, 1)"><Trash2 :size="14" /></button>
                </div>
              </div>
            </template>
            <template v-else-if="stationDraft">
              <label class="span-all">{{ t.stationName }}<input v-model.trim="stationDraft.name" required data-overlay-initial maxlength="80" /></label>
              <label class="span-all">{{ t.place }}<input v-model.trim="stationDraft.place" maxlength="100" /></label>
              <label>{{ t.lat }}<input type="number" step="any" min="-90" max="90" :value="stationDraft.lat ?? ''" @input="stationDraft.lat = numeric($event)" /></label>
              <label>{{ t.lon }}<input type="number" step="any" min="-180" max="180" :value="stationDraft.lon ?? ''" @input="stationDraft.lon = numeric($event)" /></label>
              <small class="span-all">{{ t.coordinateHint }}</small>
            </template>
          </fieldset>
        </div>
        <p v-if="failure" class="sim-issue" role="alert">{{ failure }}</p>
        <p v-if="confirmRemove" class="sim-caption">{{ t.removeConfirm }}</p>
        <footer class="sim-toolbar">
          <button v-if="existing" type="button" class="sim-link danger" :disabled="saving" @click="confirmRemove ? save(true) : confirmRemove = true">
            <Trash2 :size="14" />{{ confirmRemove || isManual(draft?.id || stationDraft?.id || '') ? t.delete : t.clearRecord }}
          </button>
          <div class="sim-actions">
            <button type="button" class="secondary-button" :disabled="saving" @click="confirmRemove ? confirmRemove = false : close()">{{ t.cancel }}</button>
            <button v-if="!confirmRemove" type="submit" class="primary-button" :disabled="saving">{{ t.save }}</button>
          </div>
        </footer>
      </form>
    </OverlayDialog>
  </section>
</template>

<style scoped>
.sim-extra,.sim-spend{display:flex;gap:8px 16px;align-items:center;flex-wrap:wrap;color:var(--muted);font-size:12px;line-height:1.65}
.sim-spend{border:1px solid var(--border);padding:12px 15px;border-radius:14px;background:var(--surface);margin-bottom:12px}
.sim-extra b,.sim-spend b{color:var(--text)}.sim-spend small{font-size:12px}.sim-spend input{background:var(--surface);color:var(--text);border:1px solid var(--border);border-radius:9px;padding:5px}
.sim-center {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 13px;
  min-width: 0;
  color: var(--text);
  font-size: .9rem;
  container-type: inline-size;
}
.sim-toolbar, .sim-tabs, .sim-actions, .sim-meta, .sim-link, .sim-name > div {
  display: flex;
  gap: 9px;
  align-items: center;
  flex-wrap: wrap;
}
.sim-toolbar { justify-content: space-between; }
.sim-tabs { gap: 3px; background: var(--surface-subtle); border: 1px solid var(--border); border-radius: 12px; padding: 3px; }
.sim-tabs button, .sim-link {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  border: 0;
  background: transparent;
  color: var(--muted-strong);
  padding: 8px 12px;
  font-weight: 550;
  font-size: .83rem;
  border-radius: 9px;
}
.sim-tabs button[aria-pressed="true"], .sim-tabs button:hover { background: var(--accent-soft); color: var(--accent-strong); }
.sim-link { padding: 5px 0; color: var(--accent-strong); }
.sim-link:hover { text-decoration: underline; }
.sim-center small, .sim-form small, .sim-caption { color: var(--muted); font-size: .79rem; line-height: 1.55; margin: 0; overflow-wrap: anywhere; }
.sim-center small { display: block; }
.sim-issue { background: var(--warning-soft); color: var(--warning); font-size: .84rem; padding: 10px 13px; border-radius: 10px; margin: 0; }
.sim-blank { text-align: center; color: var(--muted); padding: 32px 12px; }
.sim-query { display: flex; gap: 8px; align-items: center; color: var(--muted); flex: 1 1 190px; min-width: 0; padding: 0 12px; background: var(--surface-subtle); border: 1px solid var(--border); border-radius: 11px; }
.sim-query input { min-width: 0; width: 100%; padding: 10px 0; border: none; background: transparent; color: var(--text); }
.sim-query:focus-within { border-color: var(--accent); }
.sim-stats, .sim-tile { border: 1px solid var(--border); background: var(--surface); border-radius: 14px; padding: 16px; }
.sim-stats { display: grid; grid-template-columns: repeat(3, minmax(0,1fr)); background: linear-gradient(115deg, var(--accent-soft), var(--surface)); }
.sim-stats div { display: grid; gap: 3px; padding-inline: 10%; }
.sim-stats div + div { border-left: 1px solid var(--border); }
.sim-stats strong { font-size: 1.5rem; font-variant-numeric: tabular-nums; }
.sim-summary { display: grid; grid-template-columns: 1.4fr 1fr 1fr auto; gap: 12px; align-items: start; }
.sim-name, .sim-number { display: grid; gap: 4px; min-width: 0; overflow-wrap: anywhere; }
.sim-number b { font-size: 1.02rem; font-variant-numeric: tabular-nums; }
.sim-meta { border-top: 1px solid var(--border); padding-top: 9px; margin-top: 12px; gap: 6px 14px; }
.sim-meta .sim-link, .sim-form footer .sim-actions { margin-inline-start: auto; }
.sim-pill { font-size: .74rem; padding: 3px 8px; background: var(--surface-subtle); border-radius: 20px; color: var(--muted-strong); }
.sim-pill.live { background: var(--success-soft); color: var(--success); }
.caution { color: var(--warning); }
.sim-pill.caution { background: var(--warning-soft); }
.sim-notices { background: var(--warning-soft); padding: 6px 12px; border-radius: 12px; }
.sim-notices button { text-align: start; color: var(--warning); display: flex; flex-wrap: wrap; gap: 4px 12px; padding: 7px 0; background: transparent; font-size: .82rem; overflow-wrap: anywhere; }
.sim-notices button:hover strong { text-decoration: underline; }
.sim-table { max-height: 235px; overflow: auto; margin-top: 8px; font-size: .8rem; font-variant-numeric: tabular-nums; }
.sim-table table { width: 100%; text-align: start; border-collapse: collapse; }
.sim-table :is(td, th) { padding: 7px; text-align: start; border-bottom: 1px solid var(--border); }
.sim-table th { position: sticky; top: 0; color: var(--muted-strong); background: var(--surface-subtle); }
.sim-world {
  position: relative;
  border-radius: 14px;
  margin: 15px;
  border: 1px solid var(--border);
  background: radial-gradient(ellipse at 55% 40%, var(--accent-soft), var(--surface-subtle));
}
.sim-world svg { display: block; width: 100%; color: var(--accent); opacity: .6; }
.sim-world > svg { aspect-ratio: 2; overflow:hidden }
.live-path{fill:none;stroke:var(--success);stroke-width:1;stroke-dasharray:4 2;stroke-linecap:round;animation:liveRoute 5s linear infinite}
@keyframes liveRoute { to{ stroke-dashoffset: -48 } }
@media(prefers-reduced-motion: reduce){.live-path{animation:none}}
.sim-pin {
  position: absolute;
  display: grid;
  place-items: center;
  width: 30px;
  height: 30px;
  padding: 6px;
  border-radius: 50%;
  border: 1px solid var(--accent-border);
  background: var(--surface);
  transform: translate(-50%, -50%);
}
.sim-pin svg { opacity: 1; }
.sim-pin:is(:hover,[aria-pressed="true"]) { box-shadow: 0 0 0 6px var(--accent-soft); border-color: var(--accent); z-index: 1; }
.sim-empty { position: absolute; left: 50%; top: 50%; transform: translate(-50%, -50%); background: var(--surface); padding: 7px 12px; border-radius: 10px; color: var(--muted-strong); white-space: nowrap; }
.sim-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 250px), 1fr)); gap: 12px; }
.sim-grid .sim-tile { display: grid; gap: 7px; align-content: start; overflow-wrap: anywhere; }
.sim-grid .chosen { border-color: var(--accent); background: var(--accent-soft); }
.sim-form {
  display: flex;
  flex-direction: column;
  padding: 0 18px;
  max-height: min(850px, calc(100dvh - 78px));
  overflow: hidden;
  color: var(--text);
  font-size: .9rem;
}
.sim-form > .sim-toolbar { flex-shrink: 0; padding-block: 12px; gap: 8px; }
.sim-form > header { border-bottom: 1px solid var(--border); }
.sim-form > footer { border-top: 1px solid var(--border); }
.sim-form > .sim-caption, .sim-form > .sim-issue { padding-block: 7px; }
.sim-form .edit-title { display: grid; flex: 1; gap: 2px; min-width: 0; }
.sim-form .edit-title small { color: var(--accent-strong); }
.sim-form .edit-section { margin-top: 6px; color: var(--text); font-size: .92rem; }
.sim-form .edit-section:not(:first-child) { border-top: 1px solid var(--border); padding-top: 16px; }
.sim-form label:has(> .ui-check) {
  display:flex;
  align-items:center;
  gap:9px;
  cursor:pointer;
  min-height:36px;
  color:var(--text);
}
.sim-form .ui-check { flex-shrink:0; }
.sim-form > .sim-fields { min-height: 0; overflow: auto; overscroll-behavior: contain; }
@media (max-width:420px) {
  .sim-form { padding-inline: 14px; }
  .sim-form > .sim-toolbar { padding-block: 9px; }
}
.sim-form fieldset { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; padding: 8px 4px 16px; margin: 0; border: 0; min-width: 0; }
.sim-form label { display: grid; gap: 5px; font-size: .82rem; color: var(--muted-strong); }
.sim-form :is(input:not([type="checkbox"]), textarea, select) { width: 100%; min-width: 0; font-size: .9rem; padding: 10px; color: var(--text); border: 1px solid var(--border); border-radius: 10px; background: var(--surface-subtle); }
.sim-form textarea { resize: vertical; }
.sim-form .span-all { grid-column: 1/-1; }
.sim-link.danger { color: var(--danger); }
@container (max-width: 610px) {
  .sim-summary { grid-template-columns: minmax(0,1fr) minmax(0, 1fr) auto; }
  .sim-summary .sim-actions { grid-area: 1 / 3; }
  .sim-name { grid-column: 1/3; }
  .sim-number + .sim-number { grid-column: 2/4; }
  .sim-stats { padding: 12px 3px; }
  .sim-tile { padding: 12px; }
  .sim-tabs button { padding-inline: 9px; }
  .sim-meta { gap: 6px 10px; }
}
@media (max-width: 420px) {
  .sim-form fieldset { grid-template-columns: minmax(0, 1fr); }
}
</style>
