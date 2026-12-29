<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { gateway } from '../../api/client'
import type { Message } from '../../api/types'
import { messageTime } from '../../utils/homesimDisplay'
import { latestMatchingSMS, type SMSDispatch } from './smsDispatch'
import { smsDispatchLabels } from './smsDispatchLabels'

const props = defineProps<{ attempt: SMSDispatch; blocked: string }>()
const emit = defineEmits<{ retry: []; release: [] }>()
const { t, locale } = useI18n()
const copy = computed(() => smsDispatchLabels(locale.value))
const state = ref<'idle' | 'checking' | 'done' | 'failed'>('idle')
const match = ref<Message>()
const exact = computed(() => match.value?.request_id === props.attempt.id)

// Read only this line and peer. No read receipts, navigation or writes, and
// never infer success from the most recent matching message.
async function check() {
  if (state.value === 'checking') return
  state.value = 'checking'
  match.value = undefined
  const attempt = props.attempt
  try {
    const page = await gateway.listMessages({ line_id: attempt.line, peer: attempt.recipient })
    match.value = latestMatchingSMS(page.items, attempt)
    state.value = 'done'
  } catch {
    state.value = 'failed'
  }
}
</script>

<template>
  <div class="sms-send-review">
    <p v-if="!exact" role="alert">{{ copy.uncertain }}</p>
    <p v-if="blocked">{{ blocked }}</p>
    <p role="status">
      <template v-if="state === 'checking'">{{ copy.checking }}</template>
      <template v-else-if="state === 'failed'">{{ copy.failed }}</template>
      <template v-else-if="match">
        {{ exact ? copy.exact : copy.match }} · <time :datetime="match.timestamp">{{ messageTime(match.timestamp) }}</time>
        <template v-if="match.delivery_status"> · {{ t(match.delivery_status === 'failed' ? 'messages.sendFailed' : 'messages.' + match.delivery_status) }}</template>
        <template v-if="!exact"> · {{ copy.caution }}</template>
      </template>
      <template v-else-if="state === 'done'">{{ copy.none }}</template>
    </p>
    <div>
      <button type="button" class="text-button" :disabled="state === 'checking'" @click="check">{{ copy.check }}</button>
      <button type="button" class="text-button" :disabled="exact || state === 'checking' || Boolean(blocked)" @click="emit('retry')">{{ copy.retry }}</button>
      <button type="button" class="text-button" :disabled="state === 'checking'" @click="emit('release')">{{ copy.release }}</button>
    </div>
  </div>
</template>

<style scoped>
.sms-send-review { margin-top: 6px; padding: 8px 12px; background: var(--surface-subtle); border: 1px solid var(--border); border-radius: var(--radius-md); font-size: .8rem; }
.sms-send-review p { margin: 0; overflow-wrap: anywhere; line-height: 1.5; }
.sms-send-review p + p { color: var(--muted); }
.sms-send-review div { display: flex; flex-wrap: wrap; gap: 2px 12px; }
.sms-send-review button { min-height: 32px; font-size: inherit; }
</style>
