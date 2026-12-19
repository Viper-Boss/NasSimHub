<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { fixtureMode, writeJSON } from '../api/client'
import { ApiError } from '../api/types'
import { lanWord } from '../i18n/rustSimHubLAN'
import { requestConfirmation } from '../state/confirmation'

type Device = {
  origin: string
  device_key: string
  nas_key: string
  request_id?: string
  checked_at?: string
}
type Reply = { devices?: Device[]; device?: Device }

const endpoint = '/api/v1/nodes/rustsimhub-lan'
const devices = ref<Device[]>([])
const origin = ref('')
const deviceKey = ref('')
const certificate = ref('')
const busy = ref(false)
const error = ref('')
const notice = ref('')
const sorted = computed(() => [...devices.value].sort((left, right) => left.origin.localeCompare(right.origin)))

async function send(action: string, fields: Record<string, string> = {}) {
  return await writeJSON(endpoint, 'POST', { action, ...fields }, 200, undefined, 24000) as Reply
}

async function run(action: string, fields: Record<string, string> = {}) {
  if (busy.value || fixtureMode) return
  busy.value = true
  error.value = ''
  notice.value = ''
  try {
    const result = await send(action, fields)
    if (action === 'list') {
      devices.value = result.devices ?? []
    } else if (action === 'remove') {
      devices.value = devices.value.filter(device => device.device_key !== fields.device_key)
    } else if (result.device) {
      devices.value = [...devices.value.filter(device => device.device_key !== result.device?.device_key), result.device]
    }
  } catch (cause) {
    error.value = cause instanceof ApiError ? cause.code || 'error' : 'error'
    if (action === 'request') {
      // A lost response may have left a request on the stick. Show its saved NAS key.
      try { devices.value = (await send('list')).devices ?? devices.value } catch { /* keep last snapshot */ }
    }
  } finally {
    busy.value = false
  }
}

async function remove(device: Device) {
  if (await requestConfirmation({ title: lanWord('removeTitle') })) {
    await run('remove', { device_key: device.device_key })
  }
}

async function copy(key: string) {
  try {
    await navigator.clipboard.writeText(key)
    notice.value = lanWord('copied')
  } catch {
    notice.value = ''
  }
}

onMounted(() => void run('list'))
</script>

<template>
  <section class="rustsim-lan" aria-labelledby="rustsim-lan-title">
    <div class="lan-actions lan-heading">
      <h2 id="rustsim-lan-title">{{ lanWord('title') }}</h2>
      <button type="button" class="lan-button" :disabled="fixtureMode || busy" @click="run('list')">{{ lanWord('retry') }}</button>
    </div>
    <p>{{ lanWord('guide') }}</p>
    <p v-if="fixtureMode">{{ lanWord('demo') }}</p>
    <form @submit.prevent="run('request', { origin, device_key: deviceKey, certificate })">
      <div class="lan-inputs">
        <label>{{ lanWord('origin') }}<input v-model.trim="origin" required type="url" maxlength="96" autocomplete="off" placeholder="https://192.168.1.20" /></label>
        <label>{{ lanWord('deviceKey') }}<input v-model.trim="deviceKey" required pattern="[a-fA-F0-9]{64}" maxlength="64" spellcheck="false" autocomplete="off" /></label>
      </div>
      <details>
        <summary class="ui-disclosure-summary">{{ lanWord('trust') }}</summary>
        <p>{{ lanWord('certHelp') }}</p>
        <label>{{ lanWord('certificate') }}<input v-model.trim="certificate" maxlength="110" spellcheck="false" autocomplete="off" /></label>
      </details>
      <div class="lan-actions">
        <button class="lan-button lan-primary" :disabled="fixtureMode || busy">{{ lanWord('submit') }}</button>
        <span>{{ lanWord('scopes') }}</span>
      </div>
    </form>
    <p v-if="busy" role="status">{{ lanWord('loading') }}</p>
    <p v-if="error" class="lan-error" role="alert">{{ lanWord(error) }}</p>
    <p v-if="notice" role="status">{{ notice }}</p>
    <p v-if="!sorted.length && !busy && !fixtureMode">{{ lanWord('empty') }}</p>
    <ul v-if="sorted.length">
      <li v-for="device in sorted" :key="device.device_key">
        <div class="lan-actions lan-heading">
          <strong>{{ device.origin }}</strong>
          <span v-if="device.checked_at">{{ lanWord('checked') }} {{ new Date(device.checked_at).toLocaleString() }}</span>
          <span v-else>{{ lanWord(device.request_id ? 'pending' : 'unconfirmed') }}</span>
        </div>
        <p v-if="device.request_id">{{ lanWord('receipt') }} <code>{{ device.request_id }}</code></p>
        <p>{{ lanWord('nasKey') }} <code>{{ device.nas_key }}</code></p>
        <div class="lan-actions">
          <button type="button" class="lan-button lan-primary" :disabled="busy" @click="run('check', { device_key: device.device_key })">{{ lanWord('verify') }}</button>
          <button type="button" class="lan-button" @click="copy(device.nas_key)">{{ lanWord('copy') }}</button>
          <button type="button" class="lan-button" :disabled="busy" @click="remove(device)">{{ lanWord('remove') }}</button>
        </div>
      </li>
    </ul>
  </section>
</template>

<style scoped>
.rustsim-lan { margin-top: 20px; padding: clamp(14px, 3vw, 20px); border: 1px solid var(--border); border-radius: 14px; background: var(--surface); overflow-wrap: anywhere; }
.rustsim-lan h2 { margin: 0; font-size: 17px; }
.rustsim-lan p, .rustsim-lan span { color: var(--muted); line-height: 1.6; }
.rustsim-lan form, .rustsim-lan label, .lan-inputs { display: grid; gap: 10px; }
.lan-inputs { grid-template-columns: repeat(auto-fit, minmax(min(100%, 230px), 1fr)); }
.rustsim-lan label { min-width: 0; }
.rustsim-lan input { min-width: 0; width: 100%; padding: 10px 12px; color: var(--text); background: var(--surface-subtle); border: 1px solid var(--border-strong); border-radius: 8px; }
.lan-actions { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; }
.lan-heading { justify-content: space-between; }
.lan-button { border: 1px solid var(--border-strong); background: var(--surface-subtle); color: var(--text); border-radius: 8px; padding: 8px 12px; cursor: pointer; }
.lan-primary { border-color: var(--accent); color: var(--accent); }
.lan-button:disabled { opacity: .5; cursor: default; }
.rustsim-lan ul { list-style: none; padding: 0; }
.rustsim-lan li { padding: 14px 0; border-top: 1px solid var(--border); }
.rustsim-lan code { color: var(--text); display: block; word-break: break-all; }
.rustsim-lan .lan-error { color: var(--danger, #e26b63); }
</style>
