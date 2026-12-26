<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { writeJSON } from '../api/client'
import { stickVersion } from '../firmwareVersion'
import { ChevronRight } from '@lucide/vue'
import { usageWord } from '../i18n/usageAndSpace'
import { useI18n } from 'vue-i18n'
import { checkRetention, checkSpace, spaceSummary, type SpaceProbe, formatSpace, type stickSpace } from './updateSpace'

const props = defineProps<{
  space: ReturnType<typeof stickSpace>
  probe?: SpaceProbe
  hub: boolean
  installed: string
  candidate: boolean
}>()
const { locale } = useI18n()
const unknown = computed(() => usageWord(locale.value, 'unknown'))
const display = (bytes: number | null) => formatSpace(bytes, unknown.value)
const plan = ref<ReturnType<typeof checkSpace>>(null)
const retention = ref<ReturnType<typeof checkRetention>>(null)
const inventory = computed(() => plan.value ?? retention.value)
const busy = ref(false)
const failed = ref(false)
let active: AbortController | undefined
let expiry: ReturnType<typeof setTimeout> | undefined
const low = computed(() => plan.value ? !!(plan.value.uploadGap || plan.value.trialGap) : props.space.low)
function reset() {
  active?.abort()
  active = undefined
  clearTimeout(expiry)
  plan.value = null
  retention.value = null
  failed.value = busy.value = false
}
watch(() => [props.probe, props.space.size], reset, { flush: 'sync' })
onUnmounted(reset)
async function probeSpace() {
  if (!props.probe || busy.value) return
  reset()
  const { id, target } = props.probe
  const size = props.space.size
  const request = active = new AbortController()
  busy.value = true
  try {
    const result = await writeJSON('/api/v1/nodes/rustsimhub-transport', 'POST',
      size ? { action: 'update_space', id, target, package_bytes: size }
        : { action: 'update_retention', id, target }, 200, request.signal, 35000)
    if (request.signal.aborted) return
    if (size) plan.value = checkSpace(result, size)
    else retention.value = checkRetention(result, target.installed)
    failed.value = !inventory.value
    expiry = setTimeout(reset, 60000)
  } catch {
    if (!request.signal.aborted) failed.value = true
  } finally {
    if (request === active) busy.value = false
  }
}
</script>

<template>
  <details class="space" :class="{low}">
    <summary class="ui-disclosure-summary"><ChevronRight class="ui-disclosure-summary__chevron" :size="15" aria-hidden="true" />
      {{ usageWord(locale, 'title') }} ·
      {{ hub ? (usageWord(locale, 'dataFree')) : (usageWord(locale, 'appFree')) }}
      <strong>{{ display(inventory?.free ?? space.free) }}</strong>
      <span v-if="low" role="status">{{ usageWord(locale, 'low') }}</span>
    </summary>
    <dl>
      <div v-if="candidate">
        <dt>{{ usageWord(locale, 'size') }}</dt>
        <dd>{{ display(space.size) }}</dd>
      </div>
      <div v-if="!hub && candidate && !plan">
        <dt>{{ usageWord(locale, 'after') }}</dt>
        <dd>{{ display(space.margin) }}</dd>
      </div>
      <template v-if="plan">
        <div><dt>{{ usageWord(locale, 'upload') }}</dt><dd>{{ display(plan.upload) }}</dd></div>
        <div><dt>{{ usageWord(locale, 'trial') }}</dt><dd>{{ display(plan.trial) }}</dd></div>
      </template>
      <div v-if="inventory?.kept?.length">
        <dt>{{ usageWord(locale, 'protected') }}</dt>
        <dd>{{ inventory.kept.map(stickVersion).join(' · ') }}</dd>
      </div>
      <div v-else>
        <dt>{{ usageWord(locale, 'keep') }}</dt>
        <dd>{{ installed && installed !== '—' ? installed : unknown }}</dd>
      </div>
      <div>
        <dt>{{ usageWord(locale, 'reclaim') }}</dt>
        <dd>{{ display(inventory?.reclaim ?? null) }}</dd>
      </div>
    </dl>
    <button v-if="probe" type="button" :disabled="busy" @click="probeSpace">
      {{ usageWord(locale, busy ? 'pending' : space.size ? 'probe' : 'inspectVersions') }}
    </button>
    <p v-if="failed" role="alert">{{ usageWord(locale, 'unavailable') }}</p>
    <p v-if="plan" role="status"><strong>{{ spaceSummary(locale, plan) }}</strong></p>
    <p v-if="plan?.trial != null">{{ usageWord(locale, 'basis') }}</p>
    <p v-else-if="hub">{{ usageWord(locale, 'hubNote') }}</p>
    <p v-else-if="!plan">{{ usageWord(locale, 'appNote') }}</p>
    <p v-if="!hub && inventory?.kept?.length">{{ usageWord(locale, 'cleanupPolicy') }}</p>
    <p v-else-if="!hub">{{ usageWord(locale, 'retained') }}</p>
  </details>
</template>

<style scoped>
.space { grid-column: 1 / -1; min-width: 0; padding: 9px 12px; border-radius: 10px; background: var(--surface-subtle); font-size: 13px; overflow-wrap: anywhere; font-variant-numeric: tabular-nums }
.space summary { cursor: pointer; color: var(--muted) }
.space strong { color: var(--text) }
.low summary, .low strong { color: light-dark(#a64613,#ffc281) }
.space span { margin-inline-start: 8px; font-weight: 650 }
.space dl { display: grid; grid-template-columns: repeat(auto-fit,minmax(min(100%,128px),1fr)); gap: 12px; margin-block: 12px }
.space button { padding: 8px 12px; background: var(--surface); color: var(--text); border: 1px solid var(--border); border-radius: 8px; cursor: pointer }
.space dt { color: var(--muted); font-size: 12px }
.space dd { margin: 0; font-weight: 650 }
</style>
