<script setup lang="ts">
import { useCommunicationLabels } from './communicationLabels'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { CalendarClock, RefreshCw, X } from '@lucide/vue'
import { fixtureMode } from '../../api/client'
import { ApiError } from '../../api/types'
import {
  cancelScheduledSMS, listScheduledSMS, scheduleSMS, type ScheduledSMS, type ScheduledSMSDraft
} from '../../api/scheduledSMS'
import { lineName } from '../../state/workspace'
import { requestConfirmation } from '../../state/confirmation'
import { groupedPhone, messageTime } from '../../utils/homesimDisplay'
import { homeTime, localTimeInput, parseLocalSchedule } from './communicationTime'
import OverlayDialog from '../OverlayDialog.vue'

const copy = useCommunicationLabels()
const props = defineProps<{ message?: ScheduledSMSDraft }>()
const emit = defineEmits<{ close: []; booked: [] }>()
const creating = ref(Boolean(props.message))
const loading = ref(false)
const saving = ref(false)
const notice = ref('')
const error = ref('')
const jobs = ref<ScheduledSMS[]>([])
const listStale = ref(false)
let pendingCancellation = ''
let retryReads = 0
const maxReadRetries = 3
const when = ref(localTimeInput(new Date(Date.now() + 10 * 60000)))
const instant = computed(() => parseLocalSchedule(when.value))
const minimum = localTimeInput(new Date(Date.now() + 60000))
const maximum = new Date()
maximum.setFullYear(maximum.getFullYear() + 1)
const zone = new Intl.DateTimeFormat().resolvedOptions().timeZone
const label = computed(() => creating.value ? copy.value.book : copy.value.list)
let timer: number | undefined
let disposed = false
let booking = { at: '', id: '' }

function problem(cause: unknown, fallback: string) {
  return cause instanceof ApiError && cause.code ? (copy.value.problems as Record<string, string>)[cause.code] || fallback : fallback
}

function stopOnDenied(cause: unknown): boolean {
  if (!(cause instanceof ApiError) || (cause.status !== 401 && cause.status !== 403)) return false
  jobs.value = []
  notice.value = ''
  pendingCancellation = ''
  listStale.value = true
  retryReads = maxReadRetries + 1
  error.value = problem(cause, copy.value.errorLoad)
  return true
}

async function refresh() {
  if (disposed || loading.value || creating.value || saving.value) return
  loading.value = true
  error.value = ''
  try {
    const next = await listScheduledSMS()
    if (disposed) return
    jobs.value = next
    if (pendingCancellation && !next.some(job => job.id === pendingCancellation && job.state === 'pending')) {
      notice.value = ''
      pendingCancellation = ''
    }
    listStale.value = false
    retryReads = 0
  } catch (cause) {
    if (disposed || stopOnDenied(cause)) return
    listStale.value = true
    retryReads++
    error.value = problem(cause, copy.value.errorLoad)
  } finally {
    loading.value = false
  }
}

async function confirmBooking() {
  if (saving.value || !props.message || !creating.value || fixtureMode) return
  if (!instant.value || Date.parse(instant.value) < Date.now() + 5000 || Date.parse(instant.value) > maximum.getTime()) {
    error.value = copy.value.errorTime
    return
  }
  saving.value = true
  error.value = ''
  try {
    if (booking.at !== instant.value) {
      booking = { at: instant.value, id: Array.from(crypto.getRandomValues(new Uint8Array(16)), b => b.toString(16).padStart(2, '0')).join('') }
    }
    const job = await scheduleSMS({ ...props.message, request_id: booking.id, send_at: booking.at })
    jobs.value = [job]
    creating.value = false
    if (job.state === 'pending') {
      notice.value = copy.value.success
      emit('booked')
    } else notice.value = copy.value.duplicate
  } catch (cause) {
    error.value = problem(cause, copy.value.errorCreate)
  } finally {
    saving.value = false
  }
  if (!creating.value) await refresh()
}

async function cancel(job: ScheduledSMS) {
  if (saving.value || loading.value || listStale.value) return
  saving.value = true
  pendingCancellation = ''
  notice.value = ''
  try {
    const accepted = await requestConfirmation({
      title: copy.value.cancelTitle, message: groupedPhone(job.to) + ' · ' + messageTime(job.send_at),
      confirmLabel: copy.value.cancel, tone: 'danger'
    })
    if (!accepted || disposed) return
    await cancelScheduledSMS(job.id)
    job.state = 'canceled'
    notice.value = copy.value.canceled
    error.value = ''
  } catch (cause) {
    if (disposed || stopOnDenied(cause)) return
    // A worker may already own the task, or the DELETE reply may be lost.
    // Reconcile via GET only. Never repeat a write or assume cancellation.
    pendingCancellation = job.id
    listStale.value = true
    retryReads = 0
    notice.value = problem(cause, copy.value.cancelError)
  } finally { saving.value = false }
  if (listStale.value) await refresh()
}

onMounted(() => {
  void refresh()
  timer = window.setInterval(() => {
    if (document.visibilityState !== 'visible') return
    const active = jobs.value.some(job => ['pending', 'sending'].includes(job.state))
    if (listStale.value ? retryReads <= maxReadRetries : active) void refresh()
  }, 10000)
})
onBeforeUnmount(() => { disposed = true; window.clearInterval(timer) })
</script>

<template>
  <OverlayDialog open :label="label" @close="!saving && emit('close')">
    <div class="schedule">
      <header>
        <CalendarClock :size="20" />
        <strong>{{ label }}</strong>
        <button v-if="!creating && !fixtureMode" type="button" class="icon-button" :aria-label="copy.refreshJobs" :disabled="saving || loading" @click="refresh"><RefreshCw :size="16" :class="{ spin: loading }" /></button>
        <button type="button" class="icon-button" :aria-label="copy.close" :disabled="saving" @click="emit('close')"><X :size="18" /></button>
      </header>
      <p v-if="notice" role="status">{{ notice }}</p>
      <p v-if="error" class="field-error" role="alert">{{ error }}</p>
      <p v-if="fixtureMode" role="status">{{ copy.demo }}</p>
      <template v-if="creating && message">
        <article>
          <strong>{{ groupedPhone(message.to) }}</strong>
          <small>{{ copy.line }} · {{ lineName(message.line_id) }}</small>
          <p>{{ message.content }}</p>
        </article>
        <label>{{ copy.localTime }} · {{ zone }}
          <input v-model="when" type="datetime-local" :min="minimum" :max="localTimeInput(maximum)" :disabled="saving" />
        </label>
        <small v-if="instant && homeTime(instant, copy.beijing)">{{ homeTime(instant, copy.beijing) }}</small>
        <small>{{ copy.keepOnline }}</small>
        <footer>
          <button type="button" class="secondary-button" :disabled="saving" @click="creating = false; refresh()">{{ copy.viewTasks }}</button>
          <button type="button" class="primary-button" :disabled="saving || !instant || fixtureMode" @click="confirmBooking">{{ saving ? copy.saving : copy.confirm }}</button>
        </footer>
      </template>
      <template v-else>
        <small>{{ copy.note }}</small>
        <p v-if="!jobs.length && !error">{{ loading ? copy.loading : copy.noTasks }}</p>
        <article v-for="job in jobs" :key="job.id">
          <div><strong>{{ groupedPhone(job.to) }}</strong><b :class="job.state">{{ copy.states[job.state] }}</b></div>
          <small>{{ lineName(job.line_id) }} · {{ messageTime(job.send_at) }}</small>
          <small v-if="homeTime(job.send_at, copy.beijing)">{{ homeTime(job.send_at, copy.beijing) }}</small>
          <p>{{ job.content }}</p>
          <small v-if="job.state === 'failed'" class="failed">{{ (copy.reasons as Record<string, string>)[job.reason || ''] || copy.sendError }}{{ copy.noRetry }}</small>
          <small v-else-if="job.state === 'uncertain'" class="uncertain">{{ copy.uncertain }}</small>
          <button v-if="job.state === 'pending'" class="secondary-button" type="button" :disabled="saving || loading || listStale" @click="cancel(job)">{{ copy.cancel }}</button>
        </article>
      </template>
    </div>
  </OverlayDialog>
</template>

<style scoped>
.schedule {display:grid;grid-template-columns:minmax(0,1fr);gap:14px;padding:20px;max-height:min(74dvh,720px);overflow:auto;overflow-wrap:anywhere}
header,footer,article > div {display:flex;align-items:center;gap:8px;flex-wrap:wrap}
header strong,article strong {flex:1}
header svg:first-child,.pending,.sending,[role=status] {color:var(--accent-strong)}
footer {justify-content:flex-end}
article,label {display:grid;gap:7px;min-width:0}
article {border-radius:14px;padding:14px;background:var(--surface-subtle);border:1px solid var(--border)}
article button {justify-self:end}
input {box-sizing:border-box;min-width:0;width:100%;padding:10px;color:var(--text);background:var(--surface-subtle);border:1px solid var(--border-strong);border-radius:var(--radius-control)}
small,b {font-size:.8rem;color:var(--muted);line-height:1.55}
p {margin:0;white-space:pre-wrap;line-height:1.55}
article p {max-height:9em;overflow:auto}
.failed,.uncertain,.field-error {color:var(--danger)}
</style>
