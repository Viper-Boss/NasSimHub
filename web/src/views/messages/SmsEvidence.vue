<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { API_ROOT, get } from '../../api/client'
import type { Message } from '../../api/types'
import { sessionState } from '../../state/session'
import {smsTimeline,smsTimelineCopy} from './smsTimeline'
import { smsEvidenceRows, smsEvidenceCopy } from './smsEvidence'

const props = defineProps<{ message: Message }>()
const { locale } = useI18n()
const zh = computed(() => locale.value.startsWith('zh'))
const labels = computed(() => smsEvidenceCopy(zh.value))
const pending = ref(false)
const opened = ref(false)
const rows = ref<string[]>([])
const timeline=ref<ReturnType<typeof smsTimeline>>([])
const words=computed(()=>smsTimelineCopy(zh.value))
let generation = 0

function reset() {
  generation++
  timeline.value=[]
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
  timeline.value=[]
  rows.value = []
  pending.value = true
  const request = ++generation
  const { id, direction, line_id, peer } = props.message
  try {
    const query = new URLSearchParams({ line_id, peer, evidence_id: id })
    const data = await get(API_ROOT + '/messages?' + query.toString())
    if(request===generation){
      const admin=sessionState.role==='admin'
      rows.value=smsEvidenceRows(data,{id,direction},admin,zh.value)
      timeline.value=smsTimeline(data,admin,zh.value)
    }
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
      <section v-if="timeline.length">
        <strong>{{words.title}}</strong>
        <ol>
         <li v-for="(step,index) in timeline" :key="index"><time :title="new Date(step.at).toLocaleString()">{{new Date(step.at).toLocaleTimeString()}}</time> {{step.text}}</li>
        </ol>
        <small>{{words.note}}</small>
      </section>
      <div role="status">
        <div v-if="pending">{{ labels.pending }}</div>
        <div v-for="row in rows" :key="row">{{ row }}</div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.sms-evidence section{border-top:1px solid var(--border);padding-block:10px;line-height:1.6}
.sms-evidence ol{padding:0 0 0 12px;margin:7px 0 6px 5px;border-left:1px solid var(--accent-border)}
.sms-evidence li{position:relative;padding-block:3px;list-style:none}
.sms-evidence li::before{content:'';width:6px;height:6px;position:absolute;border-radius:50%;background:var(--accent-strong);top:10px;left:-15.5px}
.sms-evidence time{font-variant-numeric:tabular-nums;opacity:.85;margin-right:6px}
.sms-evidence small{font-size:.76rem;color:var(--muted-strong)}
.sms-evidence { font-size: 12px; line-height: 1.6; overflow-wrap: anywhere; }
.sms-evidence button { background: none; border: 0; padding: 4px 0; color: inherit; font: inherit; cursor: pointer; text-decoration: underline; text-underline-offset: 3px; }
.sms-evidence button + button { margin-inline-start: 1rem; }
</style>
