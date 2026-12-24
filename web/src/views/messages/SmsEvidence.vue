<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { API_ROOT, get } from '../../api/client'
import type { Message } from '../../api/types'
import { sessionState } from '../../state/session'
import { smsEvidenceRows, smsEvidenceCopy } from './smsEvidence'

const props = defineProps<{ message: Message }>()
const { locale } = useI18n()
const zh = computed(() => locale.value.startsWith('zh'))
const labels = computed(() => smsEvidenceCopy(zh.value))
const pending = ref(false)
const opened = ref(false)
const rows = ref<string[]>([])
let generation = 0

function reset() {
  generation++
  rows.value = []
  pending.value = false
  opened.value = false
}
watch(() => [props.message.line_id, props.message.id, props.message.peer, props.message.direction,
  sessionState.status, sessionState.userID, sessionState.role, sessionState.allowedLineIDs.join('\0'), locale.value],
  reset, { flush: 'sync' })
onBeforeUnmount(reset)

async function load() {
  if (pending.value || sessionState.status !== 'authenticated') return
  opened.value = true
  rows.value = []
  pending.value = true
  const request = ++generation
  const { id, direction, line_id, peer } = props.message
  try {
    const query = new URLSearchParams({ line_id, peer, evidence_id: id })
    const data = await get(API_ROOT + '/messages?' + query.toString())
    if (request === generation) rows.value = smsEvidenceRows(data, { id, direction }, sessionState.role === 'admin', zh.value)
  } catch {
    if (request === generation) rows.value = [labels.value.unavailable]
  } finally {
    if (request === generation) pending.value = false
  }
}
</script>

<template>
  <div class="sms-evidence">
    <button type="button" :aria-expanded="opened" @click="opened ? reset() : load()">
      {{ opened ? labels.close : labels.open }}
    </button>
    <template v-if="opened">
      <button type="button" :disabled="pending" @click="load">{{ labels.refresh }}</button>
      <div role="status">
        <div v-if="pending">{{ labels.pending }}</div>
        <div v-for="row in rows" :key="row">{{ row }}</div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.sms-evidence { font-size: 12px; line-height: 1.6; overflow-wrap: anywhere; }
.sms-evidence button { background: none; border: 0; padding: 4px 0; color: inherit; font: inherit; cursor: pointer; text-decoration: underline; text-underline-offset: 3px; }
.sms-evidence button + button { margin-inline-start: 1rem; }
</style>
