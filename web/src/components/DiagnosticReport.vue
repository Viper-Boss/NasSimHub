<script setup lang="ts">
import { LoaderCircle, ShieldCheck } from '@lucide/vue'
import { onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { gateway } from '../api/client'
import { reportWord as word } from '../i18n/diagnosticReport'
import { collectDiagnosticReport } from '../state/diagnosticReport'

const { locale } = useI18n()
const busy = ref(false)
const preview = ref('')
const partial = ref<'missingRuntime' | 'missingLogs' | ''>('')
const notice = ref<'failure' | 'missingLogs' | 'missingRuntime' | 'success' | ''>('')
let disposed = false
onBeforeUnmount(() => { disposed = true })

async function collect(showPreview: boolean) {
  if (busy.value) return
  busy.value = true
  preview.value = ''
  partial.value = ''
  notice.value = ''
  try {
    const report = await collectDiagnosticReport(gateway)
    if (disposed) return
    if (!report) {
      notice.value = 'failure'
      return
    }
    const json = JSON.stringify(report, null, 2)
    partial.value = !report.runtime ? 'missingRuntime' : !report.logs ? 'missingLogs' : ''
    if (showPreview) preview.value = json
    else download(json)
  } catch {
    notice.value = 'failure'
  } finally {
    busy.value = false
  }
}

function download(json: string) {
  if (!json || disposed) return
  try {
    const file = new Blob([json], { type: 'application/json' })
    const link = document.createElement('a')
    const url = URL.createObjectURL(file)
    try {
      link.href = url
      link.download = 'nassimhub-diagnostics.json'
      document.body.append(link)
      link.click()
      notice.value = partial.value || 'success'
    } finally {
      link.remove()
      window.setTimeout(() => URL.revokeObjectURL(url), 1000)
    }
  } catch {
    notice.value = 'failure'
  }
}
</script>

<template>
  <div class="report">
    <div>
      <p>{{ word(locale, 'summary') }}</p>
      <p>{{ word(locale, 'privacy') }}</p>
      <p role="status" :class="{ warning: notice !== 'success' }">{{ notice && word(locale, notice) }}</p>
    </div>
    <button type="button" :disabled="busy" @click="preview ? download(preview) : collect(false)">
      <LoaderCircle v-if="busy" class="spin" :size="17" />
      <ShieldCheck v-else :size="17" />
      {{ word(locale, busy ? 'busy' : preview ? 'savePreview' : 'export') }}
    </button>
    <button type="button" :disabled="busy" :aria-expanded="!!preview" @click="preview ? preview = '' : collect(true)">
      {{ word(locale, preview ? 'close' : 'preview') }}
    </button>
    <section v-if="preview" class="preview">
      <p v-if="partial" class="warning">{{ word(locale, 'partial') }}</p>
      <pre tabindex="0" :aria-label="word(locale,'preview')">{{ preview }}</pre>
    </section>
  </div>
</template>

<style scoped>
.preview{flex:1 0 100%;min-width:0}
.preview pre{white-space:pre-wrap;overflow-wrap:anywhere;max-height:40vh;overflow:auto;padding:1rem;border:1px solid var(--border);border-radius:.75rem;font-size:.82rem}
.report { display: flex; align-items: center; flex-wrap: wrap; gap: 10px 16px; padding: 14px 0; border-bottom: 1px solid var(--border); }
.report > div { flex: 1 1 340px; min-width: 0; }
.report p { margin: 0; color: var(--muted); font-size: 13px; line-height: 1.6; }
.report [role=status] { color: var(--success); }
.report .warning { color: var(--warning); }
button { display: inline-flex; align-items: center; justify-content: center; gap: 8px; min-height: 40px; padding: 8px 14px; color: var(--accent-strong); background: var(--accent-soft); border: 1px solid var(--border); border-radius: 12px; font-size: 14px; font-weight: 600; }
button:hover { border-color: currentColor; }
button:disabled { opacity: .65; cursor: wait; }
</style>
