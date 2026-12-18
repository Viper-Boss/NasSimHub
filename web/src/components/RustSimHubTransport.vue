<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { fixtureMode, writeJSON } from '../api/client'
import { useI18n } from 'vue-i18n'
import { requestConfirmation } from '../state/confirmation'
import { transportWords } from '../i18n/rustSimHubTransport'

type Route = { address: string; certificate: string }
type Paths = { usb?: Route; wifi?: Route; bluetooth?: string }
type Device = { id: string; paths: Paths; transport: string; online: boolean; line_epoch: number }
type Response = { routes?: Route[]; devices?: Device[]; device?: Device }
const { locale } = useI18n()
const words = computed(() => transportWords(locale.value))
const devices = ref<Device[]>([])
const candidates = ref<Route[]>([])
const address = ref('')
const pin = ref('')
const usbAddress = ref('')
const usbPin = ref('')
const mac = ref('')
const code = ref('')
const imported = ref(false)
const editing = ref('')
const busy = ref(false)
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
  if (fixtureMode || busy.value) return
  busy.value = true
  error.value = ''
  try {
    const result = await send(action, extra)
    if (action === 'discover') { candidates.value = result.routes ?? []; searched.value = true }
    else if (action === 'list') devices.value = result.devices ?? []
    else { devices.value = (await send('list')).devices ?? [] }
  } catch { error.value = words.value.failed }
  finally { busy.value = false }
}
function choose(route: Route) {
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
    else await run('pair', { paths, code: code.value, import_bluetooth: imported.value })
    if (!error.value) editing.value = ''
  }
  finally { code.value = '' }
}
function edit(device: Device) {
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
  if (!fixtureMode && !error.value && !devices.value.length) void run('discover')
  // Keep the online/transport badge live without replacing the form or
  // repeatedly scanning the network while the operator has a device bound.
  refreshTimer = setInterval(async () => {
    if (fixtureMode || busy.value || refreshing || document.visibilityState !== 'visible') return
    refreshing = true
    try {
      const result = await send('list')
      if (!disposed && !busy.value) devices.value = result.devices ?? []
    }
    catch { /* Preserve the last observed state until an explicit refresh. */ }
    finally { refreshing = false }
  }, 5000)
})
onUnmounted(() => {
  disposed = true
  if (refreshTimer !== undefined) clearInterval(refreshTimer)
})
</script>

<template>
  <section class="rsh-transport">
    <div class="rsh-row">
      <h2>{{ words.title }}</h2>
      <button type="button" :disabled="busy || fixtureMode" @click="run('discover')">{{ words.discover }}</button>
    </div>
    <p>{{ words.hint }}</p>
    <div v-if="busy" role="status">{{ words.working }}</div>
    <div v-if="searched && !candidates.length && !busy">{{ words.empty }}</div>
    <ul v-if="candidates.length" class="rsh-list">
      <li v-for="route in candidates" :key="route.address">
        <div class="rsh-row"><b>{{ route.address }}</b><button type="button" :disabled="busy" @click="choose(route)">{{ words.select }}</button></div>
        <code>{{ route.certificate }}</code>
      </li>
    </ul>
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
      <div class="rsh-row"><button type="submit" :disabled="busy || fixtureMode">{{ editing ? words.save : words.pair }}</button><button v-if="editing" type="button" @click="editing = ''">{{ words.cancel }}</button><small>{{ words.order }}</small></div>
    </form>
    <p v-if="error" role="alert" class="rsh-error">{{ error }}</p>
    <div class="rsh-row"><h3>{{ words.devices }}</h3><button type="button" :disabled="busy || fixtureMode" @click="run('list')">{{ words.refresh }}</button></div>
    <ul class="rsh-list">
      <li v-for="device in devices" :key="device.id">
        <div class="rsh-row"><strong>{{ device.id }}</strong><span :class="device.online ? 'rsh-online' : ''">{{ device.online ? words.online : words.offline }} · {{ words.links[device.transport] || '—' }}</span></div>
        <small>USB {{ device.paths.usb?.address || '—' }} · Wi-Fi {{ device.paths.wifi?.address || '—' }} · Bluetooth {{ device.paths.bluetooth || '—' }}</small>
        <button type="button" :disabled="busy" @click="edit(device)">{{ words.edit }}</button>
        <button type="button" :disabled="busy" @click="remove(device)">{{ words.remove }}</button>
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
</style>
