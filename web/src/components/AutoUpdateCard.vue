<script setup lang="ts">
import { hubVersion, stickVersion } from '../firmwareVersion'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { fixtureMode } from '../api/client'
import { updateWord } from '../i18n/autoUpdate'
import { requestConfirmation } from '../state/confirmation'
import { autoUpdateState, checkUpdates, installHub, saveUpdateSettings, useAutoUpdate, type UpdateItem, type UpdateSettings } from '../state/autoUpdate'
import UpdateRing from './UpdateRing.vue'
import FleetVersions from './FleetVersions.vue'
const fleet = ref<InstanceType<typeof FleetVersions>>()

useAutoUpdate()
const { locale } = useI18n()
const word = (key: Parameters<typeof updateWord>[1]) => updateWord(locale.value, key)
const error = ref('')
const saving = ref(false)
const status = computed(() => autoUpdateState.status)
const size = (bytes: number) => (bytes / 1048576).toFixed(1) + ' MB'
const working = (item: UpdateItem) => item.phase === 'downloading' || item.phase === 'verifying' || item.kind === 'hub' && autoUpdateState.installing
const summary = computed(() => !status.value ? word('unknown') : status.value.checking ? word('checking')
  : status.value.failed ? word('unreachable') : status.value.checked.startsWith('0001') ? word('unknown') : word('checkDone'))

function describe(item: UpdateItem) {
  if (item.kind === 'hub' && autoUpdateState.installing) return word('installing')
  if (item.phase === 'error') return word(item.error === 'signature' ? 'signature' : 'failed')
  if (item.phase === 'downloading') return `${word('downloading')} · ${size(item.done)} / ${size(item.total)} · ${word(item.via === 'bt' ? 'viaBt' : 'viaGithub')}`
  return word(item.phase === 'idle' ? 'available' : item.phase)
}
async function checkAll() {
  await Promise.all([checkUpdates(), fleet.value?.refresh()])
}
async function guard(work: () => Promise<unknown>, message: 'saveFailed' | 'installFailed' | 'unreachable') {
  error.value = ''
  saving.value = true
  try { await work() } catch { error.value = word(message) } finally { saving.value = false }
}
function change(part: Partial<UpdateSettings>) {
  if (status.value) void guard(() => saveUpdateSettings({ ...status.value!.settings, ...part }), 'saveFailed')
}
async function install(item: UpdateItem) {
  const approved = item.tag
  if (await requestConfirmation({ title: word('installTitle') + hubVersion(approved), message: word('installText') })) await guard(() => installHub(approved), 'installFailed')
}
const checked = (event: Event) => (event.target as HTMLInputElement).checked
</script>

<template>
  <section class="hub-card auto-update">
    <div class="hub-row hub-between">
      <h3>{{ word('title') }}</h3>
      <button type="button" class="hub-btn" :disabled="fixtureMode || saving || status?.checking || autoUpdateState.installing" @click="guard(checkAll, 'unreachable')">{{ word('check') }}</button>
    </div>
    <p v-if="status?.checking || status?.failed || !status?.items.length" role="status" :class="{'hub-warn':status?.failed}">{{ summary }}</p>
    <section v-if="status?.automatic && (status.automatic.supported || status.settings.install_hub)" class="hub-rule gateway-auto">
      <label class="switch">
        <input class="ui-switch" type="checkbox" :aria-label="word('gatewayAuto')" :checked="status.settings.install_hub"
          :disabled="fixtureMode || saving || status.automatic.phase === 'submitted'"
          @change="change(checked($event) ? { install_hub: true, auto: true, channel: 'stable' } : { install_hub: false })" />
        <span><strong>{{ word('gatewayAuto') }}</strong>
          <small>{{ word('gatewayHint') }}</small>
          <small v-if="!status.settings.install_hub">{{ word('stableOnly') }}</small>
        </span>
      </label>
      <small v-if="status.settings.install_hub" role="status" :class="{ 'hub-warn': ['held','backup','workerMissing'].includes(status.automatic.phase) }">{{ word(status.automatic.phase) }}</small>
      <small v-if="status.automatic.previous.length">{{ word('previousVersions') }} · {{ status.automatic.previous.join(' / ') }}</small>
    </section>
    <FleetVersions ref="fleet" />
    <ul v-if="status?.items.length">
      <li v-for="item in status.items" :key="item.kind">
        <UpdateRing :size="38" :progress="item.total ? item.done / item.total : 0" :active="working(item)" :ready="item.phase === 'ready' && !working(item)" />
        <div>
          <strong>{{ word(item.kind === 'hub' ? 'hub' : 'stick') }} {{ item.kind === 'hub' ? hubVersion(item.tag) : stickVersion(item.epoch) + ' · ' + item.kind }}</strong>
          <progress v-if="item.phase==='downloading'" :aria-label="word('downloading')" :value="item.total>0?item.done:undefined" :max="item.total>0?item.total:1"/>
          <small role="status">{{ describe(item) }}<template v-if="item.targets"> · {{ item.targets }} {{ word('sticks') }}</template></small>
        </div>
        <button v-if="item.phase === 'available' || item.phase === 'error'" type="button" class="hub-btn" :disabled="saving" @click="guard(() => checkUpdates(true), 'unreachable')">{{ word('download') }}</button>
        <button v-else-if="item.phase === 'ready' && item.kind === 'hub'" type="button" class="hub-btn hub-cta" :disabled="saving || autoUpdateState.installing" @click="install(item)">{{ word('update') }}</button>
        <RouterLink v-else-if="item.phase === 'ready'" class="hub-btn hub-cta" to="/devices/node-pairing">{{ word('select') }}</RouterLink>
      </li>
    </ul>
    <p v-if="autoUpdateState.result" role="status" :class="{'hub-warn':autoUpdateState.result!=='installed'}">{{word(autoUpdateState.result)}}</p>
    <p v-if="error" role="alert" class="hub-warn">{{ error }}</p>
    <template v-if="status">
      <p v-if="status.native && !status.cached_worker" class="hub-tip">{{ word('worker') }}</p>
      <label class="switch"><input class="ui-switch" type="checkbox" :checked="status.settings.auto" :disabled="saving || status.settings.install_hub" @change="change({ auto: checked($event) })"><span>{{ word('auto') }}<small>{{ word('autoHint') }}</small></span></label>
      <label class="switch"><input class="ui-switch" type="checkbox" :checked="status.settings.p2p" :disabled="saving" @change="change({ p2p: checked($event) })"><span>{{ word('p2p') }}<small>{{ word('p2pHint') }}</small></span></label>
      <label class="switch"><input class="ui-switch" type="checkbox" :checked="status.settings.channel === 'beta'" :disabled="saving || status.settings.install_hub" @change="change({ channel: checked($event) ? 'beta' : 'stable' })"><span>{{ word('beta') }}</span></label>
      <small v-if="status.settings.p2p">{{ word('peers') }} {{ status.peers }} · {{ word('uploaded') }} {{ size(status.uploaded) }}</small>
    </template>
  </section>
</template>

<style scoped>
.gateway-auto {display:grid;gap:8px;overflow-wrap:anywhere}
.gateway-auto > small {padding-inline-start:54px}
.auto-update ul { display: grid; gap: 12px; margin: 0; padding: 0; list-style: none; }
.auto-update progress { width:100%; accent-color:var(--accent);height:7px;margin:5px 0 }
.auto-update li { display: flex;flex-wrap:wrap; align-items: center; gap: 13px; }
.auto-update li > div { display: grid; flex: 1 1 12rem; min-width: 0;overflow-wrap:anywhere; }
.auto-update .switch { display: flex; align-items: flex-start; gap: 11px; }
.auto-update .switch span { display: grid; gap: 2px; min-width: 0; }
</style>
