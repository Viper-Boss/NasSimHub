<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { LineSummary } from '../api/types'
import { lineTone } from '../utils/lineTone'

const { t } = useI18n()
const props = withDefaults(
  defineProps<{
    line: Pick<LineSummary, 'id' | 'line_label' | 'line_color'>
    fallback?: string
    multiline?: boolean
  }>(),
  {
    fallback: ''
  }
)

const label = computed(() => props.fallback.trim() || props.line.line_label.trim() || t('lines.line'))
// Keep the number on one line whenever it fits without hiding the last
// digits on mobile. Names and non-numeric labels can wrap independently.
const split = computed(() => props.multiline
  ? /^(.+?)\s+(\+\d[\d ()-]{5,})$/.exec(label.value)
  : null)
const tone = computed(() => lineTone(props.line))
const toneStyle = computed(() => ({
  color: tone.value.foreground,
  backgroundColor: tone.value.background,
  borderColor: tone.value.border
}))
</script>

<template>
  <span
    class="line-tag"
    :class="{ 'line-tag--wrap': multiline }"
    :style="toneStyle"
    :title="label"
    :aria-label="t('lines.communicationLine', { label })"
  >
    <template v-if="split">{{ split[1] }} <bdi dir="ltr">{{ split[2] }}</bdi></template>
    <template v-else>{{ label }}</template>
  </span>
</template>

<style scoped>
.line-tag {
  display: inline-block;
  width: fit-content;
  max-width: min(100%, 226px);
  height: 22px;
  flex: 0 0 auto;
  align-items: center;
  padding: 0 7px;
  overflow: hidden;
  font-size: 12px;
  font-weight: 700;
  line-height: 20px;
  text-overflow: ellipsis;
  white-space: nowrap;
  border: 1px solid transparent;
  border-radius: var(--radius-xs);
}

.line-tag--wrap {
  max-width: 100%;
  height: auto;
  line-height: 1.45;
  white-space: normal;
  overflow-wrap: anywhere;
  padding-block: 2px;
  text-align: start;
}
.line-tag--wrap bdi {
  display: inline-block;
  max-width: 100%;
  font-variant-numeric: tabular-nums;
}
</style>
