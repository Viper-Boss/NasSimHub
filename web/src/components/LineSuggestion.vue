<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { LineSummary } from '../api/types'
import { lineDisplayLabel } from '../utils/lineIdentity'
import { suggestionCopy } from '../i18n/lineSuggestion'
import { suggestLine } from '../utils/lineSuggestion'

const props=defineProps<{lines:LineSummary[]; occupied:ReadonlySet<string>; target:string; selected:string}>()
const {locale}=useI18n()
const text=computed(()=>suggestionCopy(locale.value))
const best=computed(()=>suggestLine(props.lines,props.occupied,props.target))
const reason=computed(()=>{
  const row=best.value
  if(!row)return ''
  const labels=text.value
  return [
    row.signal==null?'':labels.signal+row.signal+'%',
    row.minutes==null?'':labels.minutes(row.minutes),
    row.same?labels.region+row.country:'',
    row.roaming?labels.roaming:''
  ].filter(Boolean).join(' · ')
})
</script>

<template>
  <aside v-if="best" class="line-suggestion">
    <span>{{ selected===best.line.id?text.current:text.suggested }}</span>
    <strong>{{ lineDisplayLabel(best.line) }}</strong>
    <small>{{ reason }}</small>
    <small v-if="selected!==best.line.id">{{ text.advice }}</small>
  </aside>
</template>

<style scoped>
.line-suggestion{margin:0 0 6px;border-radius:12px;padding:8px 10px;color:var(--text);background:color-mix(in srgb,var(--accent) 8%,transparent);font-size:12px;line-height:1.5;overflow-wrap:anywhere}
.line-suggestion span{color:var(--accent);font-weight:600;margin-right:8px}
.line-suggestion small{display:block;color:var(--muted);font-size:11px}
</style>
