<script setup lang="ts">
import { audioWord } from '../i18n/audioReview'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { RecordingEntry } from '../api/types'
import { sessionState } from '../state/session'
import { checkRecording, recordingStatus, type Check } from '../utils/recordingAudit'

const props = defineProps<{ recording: RecordingEntry }>()
const { locale } = useI18n()
const result = ref<Awaited<ReturnType<typeof checkRecording>>>()
const busy = ref(false)
const status = computed(()=>recordingStatus(props.recording))
const canRead = computed(()=>sessionState.status === 'authenticated' &&
  props.recording.call_id === props.recording.call.id &&
  (sessionState.role === 'admin' || sessionState.allowedLineIDs.includes(props.recording.call.line_id)))
const notices = computed(()=>{
  const rows = [status.value, result.value?.code]
  return rows.filter((code):code is Check=>!!code).map(code=>audioWord(locale.value,code))
})
let request:AbortController|undefined
let timeout: ReturnType<typeof setTimeout>|undefined
function reset() {
  clearTimeout(timeout)
  request?.abort()
  request = undefined
  busy.value = false
  result.value = undefined
}
watch(()=>JSON.stringify([
  sessionState.userID, sessionState.status, sessionState.role, sessionState.allowedLineIDs,
  props.recording.id, props.recording.call_id, props.recording.call.line_id, props.recording.status,
  props.recording.size_bytes, props.recording.duration_seconds, props.recording.failure_code,
  props.recording.playable, props.recording.download_url
]),reset,{flush:'sync'})
onBeforeUnmount(reset)
async function inspect() {
  if (!canRead.value || busy.value) return
  const control = new AbortController()
  request = control
  busy.value = true
  result.value = undefined
  timeout = setTimeout(()=>control.abort(),30000)
  try {
    const audit = await checkRecording(props.recording,control.signal)
    if (request === control) result.value = control.signal.aborted ? {code:'notRead'} : audit
  } catch {
    if (request === control) result.value = {code:'notRead'}
  } finally {
    if (request === control) { clearTimeout(timeout); busy.value = false; request = undefined }
  }
}
</script>
<template>
  <section v-if="canRead" class="audit">
    <header>
      <strong>{{audioWord(locale,'integrity')}}</strong>
      <button v-if="!status || status==='partial'" type="button" class="secondary-button" :disabled="busy" @click="inspect">
        {{ busy ? audioWord(locale,'busy') : audioWord(locale,'check') }}
      </button>
    </header>
    <p>{{audioWord(locale,'segment')}} {{recording.segment_index}} · {{audioWord(locale,'catalog')}}
      {{ recording.duration_seconds || (recording.playable && recording.size_bytes ? '<1' : '0') }} s
      <template v-if="result?.seconds != null"> · {{audioWord(locale,'file')}} {{result.seconds.toFixed(2)}} s</template>
    </p>
    <div role="status"><p v-for="notice in notices" :key="notice">{{notice}}</p></div>
    <small>{{audioWord(locale,'scope')}}</small>
  </section>
</template>
<style scoped>
.audit { width:min(100%,760px); margin:0 0 20px; padding:14px 16px; border:1px solid var(--border); border-radius:14px; background:var(--surface); overflow-wrap:anywhere }
header { display:flex; align-items:center; justify-content:space-between; gap:8px; flex-wrap:wrap }
p { margin:6px 0; font-size:13px; color:var(--text); font-variant-numeric:tabular-nums }
small { color:var(--muted); line-height:1.5 }
</style>
