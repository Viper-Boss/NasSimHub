<script setup lang="ts">
import { translations } from '../i18n/mailboxClip'
import { computed, ref, watch, onUnmounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { fixtureMode, loadMailboxClip } from '../api/client'
import { voicemail } from '../api/hubOps'
import { requestConfirmation } from '../state/confirmation'
const props = defineProps<{ id: string; ready: boolean }>()
const emit = defineEmits<{ refresh: [] }>()
const { locale } = useI18n()
const zh = computed(() => locale.value.startsWith('zh'))
const tr = (en: keyof typeof translations) => (zh.value ? translations[en] : en)
const busy = ref(false),
  src = ref(''),
  error = ref(''),
  notice = ref(false),
  saved = ref(false)
const greeting = computed(() => props.id === 'greeting')
let generation = 0
let active: AbortController | undefined
function stop() {
  generation++
  active?.abort()
  if (src.value) URL.revokeObjectURL(src.value)
  src.value = ''
  busy.value = false
  error.value = ''
  saved.value = false
}
watch(() => props.id, stop)
onUnmounted(stop)
async function listen() {
  if (busy.value || fixtureMode) return
  stop()
  const n = generation
  active = new AbortController()
  busy.value = true
  try {
    const clip = await loadMailboxClip(props.id, active.signal)
    if (n === generation) src.value = URL.createObjectURL(clip)
  } catch {
    if (n === generation) error.value = tr('Cannot play this clip. Refresh the inbox.')
  } finally {
    if (n === generation) busy.value = false
  }
}
async function upload(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file || !notice.value || busy.value || fixtureMode) return
  stop()
  const n = generation
  busy.value = true
  try {
    if (file.size > 2500000) throw new Error()
    const reader = new FileReader()
    const wav = await new Promise<string>((resolve, reject) => {
      reader.onload = () => resolve(String(reader.result).split(',')[1] || '')
      reader.onerror = reject
      reader.readAsDataURL(file)
    })
    if (n !== generation || !notice.value) return
    if (props.ready && !(await requestConfirmation({ title: tr('Replace the current greeting?') })))
      return
    if (n !== generation) return
    await voicemail({ action: 'greeting', wav, notice: notice.value })
    if (n === generation) {
      notice.value = false
      saved.value = true
      emit('refresh')
    }
  } catch {
    if (n === generation) error.value = tr('Upload failed. Check the file format, volume and length.')
  } finally {
    if (n === generation) busy.value = false
  }
}
async function erase() {
  const n = generation
  if (
    fixtureMode ||
    busy.value ||
    !(await requestConfirmation({ title: tr('Permanently delete this message and its transcript?') })) ||
    n !== generation
  )
    return
  busy.value = true
  try {
    await voicemail({ action: 'delete', id: props.id })
    stop()
    emit('refresh')
  } catch {
    error.value = tr('Could not delete. Refresh and retry.')
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div class="mailbox-clip">
    <template v-if="greeting">
      <strong>{{ tr('Custom greeting') }}</strong>
      <p>
        {{
          tr(
            'Standalone voicemail works offline. Upload a 1–25 s mono 16-bit PCM WAV disclosing recording and any transcription. Then enable voicemail and save.'
          )
        }}
      </p>
      <label
        ><input v-model="notice" type="checkbox" class="ui-check" :disabled="busy" />{{
          tr('The greeting includes the notice')
        }}</label
      >
      <input
        type="file"
        accept="audio/wav,.wav"
        :disabled="fixtureMode || busy || !notice"
        @change="upload"
      />
      <small v-if="saved">{{ tr('Greeting saved') }}</small>
    </template>
    <div v-if="ready" class="actions">
      <button
        type="button"
        class="secondary-button"
        :disabled="busy || fixtureMode"
        @click="src ? stop() : listen()"
      >
        {{ src ? tr('Close player') : greeting ? tr('Preview greeting') : tr('Listen') }}
      </button>
      <button
        v-if="!greeting"
        type="button"
        class="secondary-button"
        :disabled="busy || fixtureMode"
        @click="erase"
      >
        {{ tr('Delete message') }}
      </button>
    </div>
    <audio v-if="src" :src="src" controls preload="metadata" />
    <small v-if="error" role="alert">{{ error }}</small>
  </div>
</template>
<style scoped>
.mailbox-clip {
  display: grid;
  gap: 10px;
  padding: 12px 0;
  border-block: 1px solid var(--border);
  min-width: 0;
}
p,
small {
  font-size: 13px;
  color: var(--muted);
  line-height: 1.6;
  margin: 0;
}
input[type='file'],
audio {
  width: 100%;
  min-width: 0;
}
.actions,
label {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
[role='alert'] {
  color: var(--danger);
}
</style>
