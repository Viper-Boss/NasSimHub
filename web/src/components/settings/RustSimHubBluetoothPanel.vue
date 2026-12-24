<script setup lang="ts">
import { stickVersion } from '../../firmwareVersion'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Bluetooth, LoaderCircle } from '@lucide/vue'
import {
  getBluetoothBindings, pairBluetoothCandidate, scanBluetoothCandidates, setBluetoothEnabled, verifyBluetoothBinding,
  type BluetoothBinding, type BluetoothCandidate
} from '../../api/rustSimHubBluetooth'
import { ApiError } from '../../api/types'
import { fixtureMode } from '../../api/client'
import { rustSimHubPairing } from '../../i18n/rustSimHubPairing'
import { rustSimHubBluetoothMessages } from '../../i18n/rustSimHubBluetoothMessages'
import { bootstrapResource, devicesResource, displayModuleLines, lineKey } from '../../state/workspace'
import SelectControl from '../SelectControl.vue'
import SettingsSection from './SettingsSection.vue'

const { locale } = useI18n()
const copy = computed(() => rustSimHubBluetoothMessages(locale.value))
const pairingCopy = computed(() => rustSimHubPairing(locale.value))
const available = ref<boolean | null>(null)
const enabled = ref(false)
const modeUnconfirmed = ref(false)
const bindings = ref<BluetoothBinding[]>([])
const candidates = ref<BluetoothCandidate[]>([])
const peer = ref('')
const deviceOnlyLine = ':device-only'
const line = ref(deviceOnlyLine)
const code = ref('')
const scanned = ref(false)
const running = ref<'load' | 'mode' | 'scan' | 'pair' | 'verify' | null>(null)
const uncertain = ref(false)
const notice = ref('')
const error = ref('')
let active: AbortController | undefined

const selection = computed(() => candidates.value.find(item => item.mac === peer.value))
const existing = computed(() => bindings.value.find(item => item.mac === peer.value))
const selectedLine = computed(() => existing.value?.device_only ? deviceOnlyLine : existing.value?.line_id ?? line.value)
const lines = computed(() =>
  displayModuleLines(bootstrapResource.data?.lines || [], devicesResource.data)
)
const lineOptions = computed(() => [
  { value: deviceOnlyLine, label: copy.value.deviceOnly, disabled: false },
  ...lines.value.map(item => ({
    value: lineKey(item),
    label: item.line_label?.trim() || lineKey(item),
    disabled: bindings.value.some(bound => bound.line_id === lineKey(item) && bound.mac !== peer.value)
  }))
])
const canPair = computed(() =>
  available.value && enabled.value && !modeUnconfirmed.value && !running.value && !uncertain.value && !!selection.value && /^[0-9]{6}$/.test(code.value) &&
  lineOptions.value.some(option => option.value === selectedLine.value && !option.disabled)
)

watch([peer, line], () => { code.value = '' }, { flush: 'sync' })

function start(kind: NonNullable<typeof running.value>): AbortController | undefined {
  if (active || fixtureMode) return
  active = new AbortController()
  running.value = kind
  notice.value = ''
  error.value = ''
  return active
}

function finish(operation: AbortController): void {
  if (active !== operation) return
  active = undefined
  running.value = null
}

async function load(): Promise<void> {
  const operation = start('load')
  if (!operation) return
  try {
    const settings = await getBluetoothBindings()
    if (operation.signal.aborted) return
    available.value = settings.available
    enabled.value = settings.enabled
    modeUnconfirmed.value = false
    bindings.value = settings.bindings
    peer.value = ''
    line.value = deviceOnlyLine
    code.value = ''
    candidates.value = []
    scanned.value = false
    if (uncertain.value) {
      notice.value = copy.value.refreshed
      uncertain.value = false
    }
  } catch {
    if (!operation.signal.aborted) {
      modeUnconfirmed.value = true
      error.value = copy.value.readFailed
    }
  } finally {
    finish(operation)
  }
}

async function toggle(): Promise<void> {
  const operation = start('mode')
  if (!operation) return
  const next = !enabled.value
  try {
    await setBluetoothEnabled(next, operation.signal)
    if (operation.signal.aborted) return
    enabled.value = next
    peer.value = ''
    code.value = ''
    candidates.value = []
    scanned.value = false
  } catch (failure) {
    if (operation.signal.aborted) return
    if (failure instanceof ApiError && failure.code === 'bluetooth_busy') {
      error.value = copy.value.finishCall
    } else {
      modeUnconfirmed.value = true
      error.value = copy.value.switchUnknown
    }
  } finally {
    finish(operation)
  }
}

async function scan(): Promise<void> {
  const operation = start('scan')
  if (!operation) return
  peer.value = ''
  code.value = ''
  candidates.value = []
  scanned.value = false
  try {
    const result = await scanBluetoothCandidates(operation.signal)
    if (operation.signal.aborted) return
    candidates.value = result
    scanned.value = true
  } catch {
    if (!operation.signal.aborted) error.value = copy.value.scanFailed
  } finally {
    finish(operation)
  }
}

async function pair(): Promise<void> {
  const stick = selection.value
  if (!stick || !canPair.value) return
  const operation = start('pair')
  if (!operation) return
  const submittedCode = code.value
  const replacing = !!existing.value
  const lineID = selectedLine.value === deviceOnlyLine ? '' : selectedLine.value
  code.value = ''
  try {
    const result = await pairBluetoothCandidate(stick, lineID, submittedCode, operation.signal, replacing)
    if (operation.signal.aborted) return
    bindings.value = [...bindings.value.filter(bound => bound.mac !== result.mac), result]
    peer.value = ''
    line.value = deviceOnlyLine
    notice.value = copy.value.saved
  } catch (failure) {
    if (operation.signal.aborted) return
    const reason = failure instanceof ApiError ? failure.code : undefined
    if (reason === 'bluetooth_candidate_changed') {
      candidates.value = []
      peer.value = ''
      scanned.value = false
      error.value = copy.value.changed
    } else if (reason === 'bluetooth_pairing_conflict') {
      error.value = copy.value.conflict
    } else if (reason === 'bluetooth_pairing_window_closed') {
      error.value = copy.value.windowClosed
    } else if (reason === 'bluetooth_pairing_code_rejected') {
      error.value = copy.value.codeRejected
    } else if (reason === 'bluetooth_pairing_failed') {
      error.value = copy.value.refused
    } else if (reason === 'bluetooth_busy') {
      error.value = copy.value.busy
    } else {
      uncertain.value = true
      error.value = copy.value.unknown
    }
  } finally {
    finish(operation)
  }
}

async function verify(binding: BluetoothBinding): Promise<void> {
  const operation = start('verify')
  if (!operation) return
  try {
    await verifyBluetoothBinding(binding)
    if (!operation.signal.aborted) notice.value = copy.value.verified + ' ' + binding.mac
  } catch (failure) {
    if (operation.signal.aborted) return
    error.value = failure instanceof ApiError && failure.code === 'bluetooth_binding_denied'
      ? copy.value.denied
      : copy.value.verifyFailed
  } finally {
    finish(operation)
  }
}

onMounted(load)
onBeforeUnmount(() => {
  active?.abort()
  active = undefined
  code.value = ''
})
</script>

<template>
  <SettingsSection :title="copy.title" title-id="rustsimhub-bluetooth-title" mode="modules">
    <template #icon><Bluetooth :size="18" /></template>
    <div class="bluetooth-panel">
      <div class="bluetooth-actions">
        <label v-if="available" class="bluetooth-actions">
          <input class="ui-switch" type="checkbox" role="switch" :checked="enabled"
            :disabled="!!running || modeUnconfirmed" @click.prevent="toggle" />
          <span>{{ copy.title }}</span>
        </label>
        <button v-if="available && enabled" class="primary-button" type="button" :disabled="!!running || modeUnconfirmed" @click="scan">
          {{ copy.scan }}
        </button>
        <button class="text-button" type="button" :disabled="fixtureMode || !!running" @click="load">
          {{ copy.refresh }}
        </button>
        <span v-if="running" role="status" class="bluetooth-actions">
          <LoaderCircle class="spin" :size="16" aria-hidden="true" />{{ copy.working }}
        </span>
      </div>
      <p v-if="fixtureMode">{{ pairingCopy.demo }}</p>
      <p v-else-if="available === false">{{ copy.unavailable }}</p>
      <p v-else-if="available && !enabled">{{ copy.disabled }}</p>
      <p v-if="error" role="alert" class="field-error">{{ error }}</p>
      <p v-if="notice" role="status">{{ notice }}</p>

      <template v-if="available">
        <p v-if="scanned && !candidates.length">
          {{ copy.noneFound }}
        </p>
        <form v-if="enabled && candidates.length" class="bluetooth-pair" @submit.prevent="pair">
          <SelectControl v-model="peer" :options="candidates.map(item => ({ value: item.mac, label: item.mac }))"
            :label="copy.select" :disabled="!!running" />
          <template v-if="selection">
            <dl class="bluetooth-details">
              <div><dt>Wi-Fi IP</dt><dd>{{ selection.wifi_ip || '—' }}</dd></div>
              <div><dt>{{ copy.capacity }}</dt><dd>{{ selection.capacity_mib ? selection.capacity_mib + ' MiB' : '—' }}</dd></div>
              <div><dt>{{ copy.slot }}</dt><dd>{{ selection.boot_slot || '—' }}</dd></div>
              <div><dt>MAC</dt><dd>{{ selection.mac }}</dd></div>
              <div><dt>{{ copy.firmware }}</dt><dd>{{ stickVersion(selection.firmware_version) }}</dd></div>
            </dl>
            <p v-if="existing">{{ copy.rebindHint }}</p>
            <template v-else>
              <SelectControl v-model="line" :options="lineOptions" :label="copy.assign" :disabled="!!running" />
            </template>
            <p v-if="selectedLine === deviceOnlyLine">{{ copy.deviceOnlyHint }}</p>
            <label class="field">
              <span>{{ copy.code }}</span>
              <input v-model="code" inputmode="numeric" type="text" maxlength="6" autocomplete="off"
                spellcheck="false" :disabled="!!running || uncertain" />
            </label>
            <p class="bluetooth-warning">{{ pairingCopy.bluetoothWrite }}</p>
            <button class="primary-button" type="submit" :disabled="!canPair">{{ existing ? copy.rebind : copy.confirm }}</button>
          </template>
        </form>

        <div class="bluetooth-bindings">
          <h4>{{ copy.bound }}</h4>
          <p v-if="!bindings.length">{{ copy.noBindings }}</p>
          <ul v-else>
            <li v-for="binding in bindings" :key="binding.mac">
              <span><strong>{{ binding.mac }}</strong><small>{{ binding.device_only ? copy.deviceOnly : lineOptions.find(item => item.value === binding.line_id)?.label || binding.line_id }}</small></span>
              <button class="text-button" type="button" :disabled="!!running || !enabled || modeUnconfirmed" @click="verify(binding)">{{ copy.verify }}</button>
            </li>
          </ul>
        </div>
      </template>
    </div>
  </SettingsSection>
</template>

<style scoped>
.bluetooth-panel, .bluetooth-pair, .bluetooth-bindings { display: grid; gap: 0.9rem; }
.bluetooth-panel p, .bluetooth-bindings h4 { margin: 0; }
.bluetooth-actions { display: flex; flex-wrap: wrap; gap: 0.65rem; align-items: center; }
.bluetooth-pair { justify-items: start; }
.bluetooth-warning { color: var(--muted); font-size: .82rem; }
.bluetooth-details { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 9rem), 1fr)); gap: 0.75rem; width: 100%; margin: 0; }
.bluetooth-details dd, .bluetooth-bindings ul { margin: 0; }
.bluetooth-details dd { font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
.bluetooth-bindings ul { list-style: none; padding: 0; }
.bluetooth-bindings li { display: flex; flex-wrap: wrap; justify-content: space-between; gap: 0.65rem; padding-block: 0.45rem; }
.bluetooth-bindings small { display: block; }
</style>
