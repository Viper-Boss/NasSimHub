<script setup lang="ts">
import { ref, onBeforeUnmount } from 'vue'
import { Check, Copy } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
const props = defineProps<{ code: string; source?: string; when?: string }>()
const { t } = useI18n()
const copied = ref('')
const failed = ref(false)
const busy = ref(false)
let reset: ReturnType<typeof setTimeout> | undefined
let mounted = true
onBeforeUnmount(() => {
  mounted = false
  clearTimeout(reset)
})
async function copy(): Promise<void> {
  if (busy.value) return
  clearTimeout(reset)
  const code = props.code
  failed.value = false
  copied.value = ''
  busy.value = true
  try {
    if (!navigator.clipboard?.writeText) throw new Error('Clipboard unavailable')
    await navigator.clipboard.writeText(code)
    if (mounted && props.code === code) {
      copied.value = code
      reset = setTimeout(() => { copied.value = '' }, 1800)
    }
  } catch {
    failed.value = true
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <span class="sms-code-action" :class="{ 'code-tile': source }">
    <button type="button" class="sms-code-copy" :disabled="busy" :aria-label="[t('homesim.codeTitle'), source, when].filter(Boolean).join(' · ')" @click.stop="copy">
      <template v-if="source">
        <span>{{ source }}</span>
        <code>{{ code }}</code>
        <small aria-live="polite">{{ copied === code ? t('homesim.copied') : when }}</small>
      </template>
      <template v-else>
      <Check v-if="copied === code" :size="16" aria-hidden="true" /><Copy v-else :size="16" aria-hidden="true" />
      {{ t(copied === code ? 'homesim.copied' : 'homesim.copy') }}
      </template>
    </button>
    <span v-if="failed" role="alert" class="sms-code-error">{{ t('homesim.copyFailed') }}</span>
  </span>
</template>

<style scoped>
.sms-code-action { display: inline-flex; align-items: center; flex-wrap: wrap; gap: 6px; }
.sms-code-copy { display: inline-flex; align-items: center; justify-content: center; gap: 6px; min-height: 44px; padding: 8px 12px; border: 1px solid var(--accent-border); border-radius: var(--radius-control); background: var(--accent-soft); color: var(--accent-strong); font-size: .875rem; white-space: nowrap; }
.sms-code-error { color: var(--danger); font-size: .875rem; line-height: 1.5; }
.code-tile { min-width: 0; align-content: start; }
.code-tile .sms-code-copy {
  display: grid; gap: 3px; width: 100%; min-width: 0; padding: 7px 6px; text-align: center;
  grid-template-columns: minmax(0, 1fr); border-radius: 12px;
  background: linear-gradient(150deg, var(--accent-soft), var(--surface)); border-color: var(--border);
}
.code-tile .sms-code-copy:hover { border-color: var(--accent-border-strong); }
.code-tile span, .code-tile small { overflow: hidden; white-space: nowrap; text-overflow: ellipsis; font-size: .72rem; color: var(--muted-strong); }
.code-tile small { color: var(--muted); font-weight: 400; }
.code-tile code { font: 650 clamp(.8rem, 4vw, 1rem) ui-monospace, monospace; user-select: all; }
.code-tile .sms-code-error { white-space: normal; overflow-wrap: anywhere; color: var(--danger); }
@media (max-width: 420px) { .code-tile code { font-size: .78rem; } }
</style>
