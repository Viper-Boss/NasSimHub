<script setup lang="ts">
import { computed } from 'vue'
import { ChevronRight } from '@lucide/vue'
import { usageWord } from '../i18n/usageAndSpace'
import { useI18n } from 'vue-i18n'
import { formatSpace, type stickSpace } from './updateSpace'

const props = defineProps<{
  space: ReturnType<typeof stickSpace>
  hub: boolean
  installed: string
  candidate: boolean
}>()
const { locale } = useI18n()
const unknown = computed(() => usageWord(locale.value, 'unknown'))
const display = (bytes: number | null) => formatSpace(bytes, unknown.value)
const low = computed(() => props.space.low)
</script>

<template>
  <details class="space" :class="{low}">
    <summary class="ui-disclosure-summary"><ChevronRight class="ui-disclosure-summary__chevron" :size="15" aria-hidden="true" />
      {{ usageWord(locale, 'title') }} ·
      {{ hub ? (usageWord(locale, 'dataFree')) : (usageWord(locale, 'appFree')) }}
      <strong>{{ display(space.free) }}</strong>
      <span v-if="low" role="status">{{ usageWord(locale, 'low') }}</span>
    </summary>
    <dl>
      <div v-if="candidate">
        <dt>{{ usageWord(locale, 'size') }}</dt>
        <dd>{{ display(space.size) }}</dd>
      </div>
      <div v-if="!hub && candidate">
        <dt>{{ usageWord(locale, 'after') }}</dt>
        <dd>{{ display(space.margin) }}</dd>
      </div>
      <div>
        <dt>{{ usageWord(locale, 'keep') }}</dt>
        <dd>{{ installed && installed !== '—' ? installed : unknown }}</dd>
      </div>
      <div>
        <dt>{{ usageWord(locale, 'reclaim') }}</dt>
        <dd>{{ unknown }}</dd>
      </div>
    </dl>
    <p v-if="hub">{{ usageWord(locale, 'hubNote') }}</p>
    <p v-else>{{ usageWord(locale, 'appNote') }}</p>
    <p>{{ usageWord(locale, 'retained') }}</p>
  </details>
</template>

<style scoped>
.space { grid-column: 1 / -1; min-width: 0; padding: 9px 12px; border-radius: 10px; background: var(--surface-subtle); font-size: 13px; overflow-wrap: anywhere; font-variant-numeric: tabular-nums }
.space summary { cursor: pointer; color: var(--muted) }
.space strong { color: var(--text) }
.low summary, .low strong { color: light-dark(#a64613,#ffc281) }
.space span { margin-inline-start: 8px; font-weight: 650 }
.space dl { display: grid; grid-template-columns: repeat(auto-fit,minmax(min(100%,128px),1fr)); gap: 12px; margin-block: 12px }
.space dt { color: var(--muted); font-size: 12px }
.space dd { margin: 0; font-weight: 650 }
</style>
