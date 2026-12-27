<script setup lang="ts">
import { translations } from '../i18n/batchPolicies'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import SelectControl from './SelectControl.vue'
import { writeJSON } from '../api/client'
import { requestConfirmation } from '../state/confirmation'
import { transportWords } from '../i18n/rustSimHubTransport'

type Key = 'sync_sms' | 'send_sms' | 'calls' | 'forward_sms'
type Policy = Record<Key, boolean>
type Row = { id: string; epoch: number; label: string; available: boolean; policy: Policy }
const props = defineProps<{ items: Row[]; disabled: boolean; endpoint: string }>()
const emit = defineEmits<{ refresh: [] }>()
const { locale } = useI18n()
const zh = computed(() => locale.value.startsWith('zh'))
const tr = (en: keyof typeof translations) => (zh.value ? translations[en] : en)
const words = computed(() => transportWords(locale.value))
const fields = computed<Record<Key, string>>(() => ({
  sync_sms: words.value.collect,
  send_sms: words.value.sendSMS,
  calls: words.value.control,
  forward_sms: words.value.extra,
}))
const keys = Object.keys(fields.value) as Key[]
const choices = computed(() => [
  { value: 'keep', label: tr('Keep') },
  { value: 'yes', label: tr('Enable') },
  { value: 'no', label: tr('Disable') },
])
const selected = ref<string[]>([])
const edits = ref<Record<Key, string>>({
  sync_sms: 'keep',
  send_sms: 'keep',
  calls: 'keep',
  forward_sms: 'keep',
})
const changes = computed(() =>
  props.items
    .filter((d) => selected.value.includes(d.id))
    .map((d) => {
      const after = { ...d.policy }
      for (const k of keys) if (edits.value[k] !== 'keep') after[k] = edits.value[k] === 'yes'
      const diff = keys.filter((k) => after[k] !== d.policy[k])
      return { d, diff, change: { id: d.id, line_epoch: d.epoch, before: d.policy, after } }
    })
)
const invalid = computed(
  () =>
    changes.value.length !== selected.value.length ||
    selected.value.length > 16 ||
    changes.value.some(
      ({ d, change }) => !d.available || (change.after.forward_sms && !change.after.sync_sms)
    )
)
const delta = computed(() => changes.value.filter((c) => c.diff.length > 0))
const payload = computed(() => delta.value.map((c) => c.change))
const state = ref<'draft' | 'checked' | 'error' | 'done'>('draft')
const busy = ref(false)
const locked = computed(() => busy.value || props.disabled)
const signature = computed(() =>
  JSON.stringify([selected.value, edits.value, payload.value, invalid.value])
)
// A disconnect, stale poll or SIM swap must cancel a pending confirmation,
// even if a later refresh returns the same visible values.
let generation = 0
watch(
  [signature, () => props.disabled],
  () => {
    generation++
    if (state.value !== 'done') state.value = 'draft'
  },
  { flush: 'sync' }
)
watch(
  [selected, edits],
  () => {
    state.value = 'draft'
  },
  { deep: true, flush: 'sync' }
)
function download() {
  const data = changes.value.map(({ change: c }, i) => ({
    index: i + 1,
    before: c.before,
    after: c.after,
  }))
  const a = document.createElement('a')
  a.href = URL.createObjectURL(
    new Blob([JSON.stringify({ format: 1, policies: data }, null, 2)], { type: 'application/json' })
  )
  a.download = 'policy-diff.json'
  a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 5000)
}
async function run(apply: boolean) {
  if (locked.value || invalid.value || !payload.value.length || (apply && state.value !== 'checked'))
    return
  const original = generation
  busy.value = true
  try {
    if (
      apply &&
      !(await requestConfirmation({
        title: tr('Apply to selected devices') + ' · ' + delta.value.length,
        message: tr('Changes affect future activity. Each device can restore a previous policy.'),
      }))
    )
      return
    if (props.disabled || generation !== original || (apply && state.value !== 'checked')) return
    const result = (await writeJSON(
      props.endpoint,
      'POST',
      { action: apply ? 'batch_policy_apply' : 'batch_policy_preview', changes: payload.value },
      200,
      undefined,
      32000
    )) as { count: number }
    if (apply) emit('refresh')
    if (result.count !== payload.value.length || generation !== original) {
      state.value = 'error'
      return
    }
    if (apply) {
      selected.value = []
      for (const k of keys) edits.value[k] = 'keep'
    }
    state.value = apply ? 'done' : 'checked'
  } catch {
    state.value = 'error'
    if (apply) emit('refresh')
  } finally {
    busy.value = false
  }
}
const onOff = (v: boolean) => (v ? tr('On') : tr('Off'))
</script>
<template>
  <details class="batch-policy">
    <summary class="ui-disclosure-summary">{{ tr('Edit control permissions in bulk') }}</summary>
    <p>
      {{
        tr('Only selected settings change. NAS forwarding requires sync. Stick forwarding is unchanged.')
      }}
    </p>
    <div class="batch-grid">
      <label v-for="d in items" :key="d.id" class="batch-device">
        <input
          v-model="selected"
          class="ui-check"
          type="checkbox"
          :value="d.id"
          :disabled="locked || (!d.available && !selected.includes(d.id))"
        />
        {{ d.label }} <small v-if="!d.available">{{ tr('Unavailable') }}</small>
      </label>
    </div>
    <button v-if="selected.length" type="button" :disabled="locked" @click="selected = []">
      {{ tr('Clear selection') }}
    </button>
    <div class="batch-grid">
      <div v-for="k in keys" :key="k">
        <small>{{ fields[k] }}</small>
        <SelectControl v-model="edits[k]" :label="fields[k]" :options="choices" :disabled="locked" />
      </div>
    </div>
    <p v-if="invalid" role="alert">
      {{ tr('Choose up to 16 idle online devices. Check that forwarding has sync enabled.') }}
    </p>
    <ul v-if="changes.length">
      <li v-for="{ d, diff, change } in changes" :key="d.id">
        <b>{{ d.label }}</b>
        <span v-if="!diff.length">{{ tr('Unchanged') }}</span>
        <span v-for="k in diff" :key="k"
          >{{ fields[k] }} {{ onOff(d.policy[k]) }} → {{ onOff(change.after[k]) }}</span
        >
      </li>
    </ul>
    <div v-if="changes.length" class="batch-actions">
      <button type="button" class="secondary-button" :disabled="locked || invalid" @click="download">
        {{ tr('Export redacted diff') }}
      </button>
      <button
        type="button"
        class="primary-button"
        :disabled="locked || invalid || !delta.length"
        @click="run(state === 'checked')"
      >
        {{ state === 'checked' ? tr('Confirm changes') : tr('Check and preview') }} · {{ delta.length }}
      </button>
    </div>
    <p v-if="state === 'error'" role="alert">
      {{ tr('Result unconfirmed. Refresh, verify policies and calls, then preview again.') }}
    </p>
    <p v-if="state === 'done'" role="status">
      {{ tr('Saved. Restore from the history of each device.') }}
    </p>
  </details>
</template>
<style scoped>
.batch-policy {
  padding-block: 12px;
}
.batch-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(210px, 100%), 1fr));
  gap: 12px;
  margin: 12px 0;
}
.batch-actions,
.batch-device,
li {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  overflow-wrap: anywhere;
}
ul {
  padding: 0;
}
li {
  padding: 9px 0;
  border-top: 1px solid var(--border);
}
small {
  display: block;
  margin-bottom: 4px;
}
</style>
