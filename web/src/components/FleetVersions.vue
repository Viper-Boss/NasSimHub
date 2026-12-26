<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowRight, FileText, Server, Usb } from '@lucide/vue'
import { fixtureMode, getSystemMetrics, writeJSON } from '../api/client'
import { hubVersion, stickVersion } from '../firmwareVersion'
import { updateWord } from '../i18n/autoUpdate'
import { autoUpdateState } from '../state/autoUpdate'
import { compareVersions, publishedStick } from '../state/fleetVersions'
import { bootstrapResource, lineLabel } from '../state/workspace'
import UpdateSpacePreview from './UpdateSpacePreview.vue'
import FleetRollout from './FleetRollout.vue'
import { packageSize, stickSpace, usableSpace } from './updateSpace'

type Device = {
  id: string; online: boolean; registered: boolean; in_call: boolean
  resources?: { firmware_epoch?: number; build_epoch?: number; app_storage_free_bytes?: number | null; app_storage_total_bytes?: number | null }
  diagnostics?: { alerts?: string[] }
  update_authorized?: boolean
  line_epoch?: number
  paths?: { wifi?: { address: string; certificate?: string }; usb?: { address: string; certificate?: string } }
  transport?: string
}
const { locale } = useI18n()
const word = (key: Parameters<typeof updateWord>[1]) => updateWord(locale.value, key)
const status = computed(() => autoUpdateState.status)
const latest = computed(() => status.value?.latest ?? [])
const devices = ref<Device[]>([])
const failed = ref(false)
const loading = ref(false)
const hostFree = ref<number | null>(null)
const checkedAt = computed(() => {
  const stamp = Date.parse(status.value?.checked ?? '')
  return stamp > 0 ? new Date(stamp).toLocaleString(locale.value) : ''
})
const versions = computed(() => {
  const hub = latest.value.find(item => item.kind === 'hub')
  const current = status.value?.current || ''
  return [{
    id: 'hub', probe: undefined, name: 'NasSimHub', info: '',
    installed: hubVersion(current) || '—', published: hubVersion(hub?.tag) || '—',
    result: compareVersions(current, hub),
    space: status.value?.native ? {
      free: hostFree.value, size: packageSize(status.value, 'hub', hub), margin: null,
      // hubBackup always needs >512 MiB plus its 16 MiB overhead and variable data.
      low: hostFree.value !== null && hostFree.value <= 528 * 1024 ** 2
    } : null
  }, ...devices.value.map(d => {
    const board = status.value?.boards?.[d.id]
    const release = publishedStick(latest.value, board)
    const local = d.resources?.firmware_epoch || d.resources?.build_epoch || 0
    const line = d.online && d.registered && bootstrapResource.data?.lines.find(l => !l.module_only && l.device_imei === d.id)
    const route = d.transport === 'usb' && d.paths?.usb ? d.paths.usb : d.paths?.wifi || d.paths?.usb
    const address = route?.address
    const state = !d.online ? 'offline' : d.in_call ? 'inCall' : !d.registered ? 'unregistered' : 'online'
    const result = compareVersions(local, release)
    return {
      id: d.id, name: line ? lineLabel(line) : address || '…' + d.id.slice(-8),
      authorized: !!d.update_authorized, online: d.online, address,
      info: [line && address, word(state), board || word('checkBoard')].filter(Boolean).join(' · '),
      installed: stickVersion(local), published: stickVersion(release?.epoch),
      result,
      probe: d.online && !d.in_call && d.update_authorized && address && route?.certificate && d.line_epoch && local
        ? { id: d.id, tag: release?.tag, target: { address, certificate: route.certificate, line_epoch: d.line_epoch, installed: local } }
        : undefined,
      space: stickSpace(d, result === 'available'
        ? packageSize(status.value, board, release) : null)
    }
  })]
})
const logs = computed(() => {
  const groups: { title: string; tag: string; notes: string; kinds: string[] }[] = []
  for (const r of latest.value) {
    const notes = r.notes?.trim() || word('noNotes')
    const title = r.kind === 'hub' ? 'NasSimHub ' + hubVersion(r.tag) : 'RustSimHub ' + stickVersion(r.epoch)
    const same = groups.find(group => group.title === title && group.tag === r.tag && group.notes === notes)
    if (same) same.kinds.push(r.kind)
    else groups.push({ title, tag: r.tag, notes, kinds: [r.kind] })
  }
  return groups
})

let active: AbortController | undefined
async function readVolume() {
  const request = active
  hostFree.value = null
  if (!request || !status.value?.native) return
  // Only the host field describes the NAS. Agent storage may be unrelated.
  try {
    const { host } = await getSystemMetrics()
    if (!request.signal.aborted) hostFree.value = usableSpace(host?.flash_free_bytes, host?.flash_total_bytes)
  } catch { /* Leave an unavailable measurement explicitly unknown. */ }
}
watch(() => status.value?.native, readVolume)

async function refresh() {
  if (fixtureMode) return
  active?.abort()
  const request = active = new AbortController()
  loading.value = true
  void readVolume()
  try {
    const data = await writeJSON('/api/v1/nodes/rustsimhub-transport', 'POST',
      { action: 'list' }, 200, request.signal, 12000) as { devices: Device[] | null }
    if (request.signal.aborted) return
    if (!Array.isArray(data?.devices) && data?.devices !== null) throw new Error()
    devices.value = data.devices ?? []
    failed.value = false
  } catch {
    if (!request.signal.aborted) { failed.value = true; devices.value = [] }
  } finally {
    if (!request.signal.aborted) loading.value = false
  }
}
defineExpose({ refresh })
onMounted(refresh)
onUnmounted(() => active?.abort())
watch(() => status.value?.checked, (_, previous) => { if (previous) void refresh() })
</script>

<template>
  <div v-if="!fixtureMode" class="fleet-versions" :aria-busy="loading">
    <div class="hub-row hub-between">
      <strong>{{word('inventory')}}</strong>
      <small v-if="checkedAt">{{word('checkedAt')}} · {{checkedAt}}</small>
    </div>
    <div v-for="row in versions" :key="row.id" class="version-row hub-rule">
      <div>
        <strong class="hub-row"><component :is="row.id==='hub'?Server:Usb" :size="16"/>{{row.name}}</strong>
        <small v-if="row.info">{{row.info}}</small>
      </div>
      <div class="hub-row version-delta">
        <span><small>{{word('installedVersion')}}</small>{{row.installed}}</span>
        <ArrowRight :size="15"/>
        <span><small>{{word('published')}}</small>{{row.published}}</span>
      </div>
      <small :class="{'hub-good':row.result==='current', newer:row.result==='available'}">
        {{row.id==='hub' && autoUpdateState.installing ? word('waitingRestart') : word(row.result)}}
      </small>
      <UpdateSpacePreview v-if="row.space" :space="row.space" :probe="row.probe" :hub="row.id === 'hub'"
        :installed="row.installed" :candidate="row.result === 'available'" />
    </div>
    <p v-if="failed" class="hub-warn" role="alert">{{word('readFailed')}}</p>
    <p v-else-if="!loading && !devices.length">{{word('noList')}}</p>
    <FleetRollout :devices="versions.filter(d => d.id !== 'hub')" @refresh="refresh" />
    <details v-for="log in logs" :key="log.kinds[0]" class="hub-tip">
      <summary class="ui-disclosure-summary"><FileText :size="15"/> {{word('notes')}} · {{log.title}}
        <small v-if="log.kinds[0]!=='hub'">{{log.kinds.join(' / ')}}</small>
      </summary>
      <p dir="auto">{{log.notes}}</p>
    </details>
  </div>
</template>

<style scoped>
.fleet-versions{display:grid;min-width:0;gap:10px;container-type:inline-size}
.version-row{display:grid;grid-template-columns:minmax(0,1.25fr) minmax(0,1fr) minmax(0,.65fr);align-items:center;gap:6px 14px}
.version-row>small{text-align:end}
.version-row svg, .version-row .newer{color:var(--accent)}
.version-delta{font-weight:600;font-variant-numeric:tabular-nums}
.version-delta span{display:grid;line-height:1.4}
.version-delta small{font-weight:400;font-size:12px}
details{min-width:0;overflow-wrap:anywhere}
summary svg{vertical-align:middle}
details p{white-space:pre-wrap;max-height:15rem;overflow:auto;color:var(--text)}
@container(max-width:570px){
  .version-row{grid-template-columns:minmax(0,1fr) minmax(0,.55fr)}
  .version-delta{grid-column:1/-1;grid-row:2}
}
</style>
