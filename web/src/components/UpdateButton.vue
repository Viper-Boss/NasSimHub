<script setup lang="ts">
import { hubVersion } from '../firmwareVersion'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { updateWord } from '../i18n/autoUpdate'
import { requestConfirmation } from '../state/confirmation'
import { autoUpdateState, hubItem, installHub, isWorking, progressOf, stickItems, useAutoUpdate } from '../state/autoUpdate'
import UpdateRing from './UpdateRing.vue'

useAutoUpdate()
const { locale } = useI18n()
const router = useRouter()
const word = (key: Parameters<typeof updateWord>[1]) => updateWord(locale.value, key)
const failed = ref(false)
const items = computed(() => autoUpdateState.status?.items ?? [])
const active = computed(() => autoUpdateState.installing || isWorking(items.value))
const hubReady = computed(() => hubItem.value?.phase === 'ready')
const ready = computed(() => !active.value && (hubReady.value || stickItems.value.some(item => item.phase === 'ready')))
const checkHistory = computed(() => autoUpdateState.result === 'uncertain' && hubReady.value)
const percent = computed(() => Math.floor(progressOf(items.value) * 100))
const label = computed(() => autoUpdateState.installing ? word('installing')
  : active.value ? word('downloading') + ' ' + percent.value + '%'
  : checkHistory.value ? word('uncertain')
  : failed.value ? word('installFailed')
  : word('update') + ' · ' + (hubReady.value ? 'NasSimHub ' + hubVersion(hubItem.value?.tag) : word('stick')))

async function open() {
  if (autoUpdateState.installing) return
  if (checkHistory.value) {
    await router.push('/center/upgrades')
    return
  }
  if (active.value || !hubReady.value) {
    await router.push(ready.value ? '/devices/node-pairing' : '/center/upgrades')
    return
  }
  failed.value = false
  const approved = hubItem.value?.tag
  if (!await requestConfirmation({ title: word('installTitle') + hubVersion(approved), message: word('installText') })) return
  try { await installHub(approved) } catch { failed.value = true }
}
</script>

<template>
  <button v-if="active || ready" type="button" class="icon-button update-button" :class="{ ready }" :title="label" :aria-label="label" @click="open">
    <UpdateRing :progress="autoUpdateState.installing ? .3 : percent / 100" :active="active" :ready="ready" />
    <span v-if="ready">{{ word(checkHistory ? 'checkHistory' : hubReady ? 'update' : 'select') }}</span>
  </button>
</template>

<style scoped>
.update-button.ready { display: inline-flex; width: auto; align-items: center; gap: 5px; padding-inline: 8px 11px; color: var(--accent-strong, var(--accent)); font-size: 13px; font-weight: 600; white-space: nowrap; }
</style>
