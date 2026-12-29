<script setup lang="ts">
import { onScopeDispose, ref, shallowRef } from 'vue'
import OverlayDialog from '../OverlayDialog.vue'
import ScheduleReminder from './ScheduleReminder.vue'
import { inspect, update } from './api'
import { useWords } from './copy'
import { describeLine, useStamp } from './presentation'
import type { Item } from './model'

const props = defineProps<{ kind: 'message' | 'call'; sourceId: string }>()
const emit = defineEmits<{ close: [] }>()
const w = useWords()
const stamp = useStamp()
const current = shallowRef<Item>()
const saving = ref(false)
const saved = ref(0)
const problem = ref<'inspectError' | 'gone' | 'saveError' | ''>('')
const controller = new AbortController()
let anchor = 0
const now = () => Math.floor(anchor + performance.now())
onScopeDispose(() => controller.abort())

async function load() {
  try {
    const result = await inspect(props.kind, props.sourceId, controller.signal)
    if (controller.signal.aborted) return
    anchor = result.now - performance.now()
    current.value = result.row
  } catch (err) {
    problem.value = (err as {status?:number})?.status === 409 ? 'gone' : 'inspectError'
  }
}
async function schedule(due: number) {
  if (saving.value || !current.value || controller.signal.aborted) return
  saving.value = true
  try {
    await update('schedule', [current.value], due)
    saved.value = due
  } catch (err) {
    problem.value = (err as {status?:number})?.status === 409 ? 'gone' : 'saveError'
  } finally {
    saving.value = false
  }
}
void load()
</script>

<template>
  <ScheduleReminder v-if="current && !problem && !saved" :count="1" :now="now" :saving="saving"
    @close="emit('close')" @save="schedule">
    <div class="reference">
      <bdi>{{ describeLine(current.line_id, w.noLine).name }}</bdi> · {{ stamp(current.timestamp_ms) }}
      <p v-if="current.bucket === 'done'">{{ w.previousDone }}</p>
      <p v-else-if="current.due_ms">{{ w.scheduledAt }} {{ stamp(current.due_ms) }} · {{ w.existing }}</p>
    </div>
  </ScheduleReminder>
  <OverlayDialog v-else :open="true" :label="w.schedule" size="small" @close="emit('close')">
    <div class="result">
      <strong>{{ saved ? w.scheduled : w.schedule }}</strong>
      <p v-if="problem" role="alert">{{ w[problem] }}</p>
      <p v-else role="status">{{ saved ? new Date(saved).toLocaleString() : w.loading }}</p>
      <footer>
        <button type="button" class="secondary-button" @click="emit('close')">{{ w.close }}</button>
        <RouterLink v-if="saved || problem" class="primary-button" to="/center/followups?bucket=later" @click="emit('close')">{{ w.seeQueue }}</RouterLink>
      </footer>
    </div>
  </OverlayDialog>
</template>

<style scoped>
.reference {font-size:13px;line-height:1.6;color:var(--muted);overflow-wrap:anywhere}
.result {padding:22px;color:var(--text)}
p {margin:10px 0 0;line-height:1.6}
footer {display:flex;gap:10px;justify-content:flex-end;margin-top:20px}
</style>
