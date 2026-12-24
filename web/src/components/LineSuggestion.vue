<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { LineSummary } from '../api/types'
import { lineDisplayLabel } from '../utils/lineIdentity'
import { suggestLine } from '../utils/lineSuggestion'

const props=defineProps<{lines:LineSummary[]; occupied:ReadonlySet<string>; target:string; selected:string}>()
const {locale}=useI18n()
const zh=computed(()=>locale.value.startsWith('zh'))
const best=computed(()=>suggestLine(props.lines,props.occupied,props.target))
const reason=computed(()=>{
  const row=best.value
  if(!row)return ''
  const cn=zh.value
  return [
    row.signal==null?'':(cn?'信号 ':'Signal ')+row.signal+'%',
    row.minutes==null?'':cn?'剩余 '+row.minutes+' 分钟':row.minutes+' min left',
    row.same?(cn?'同归属国家/地区 ':'Same region ')+row.country:'',
    row.roaming?(cn?'漫游中':'Roaming'):''
  ].filter(Boolean).join(' · ')
})
</script>

<template>
  <aside v-if="best" class="line-suggestion">
    <span>{{ selected===best.line.id?(zh?'当前线路推荐':'Current line suggested'):(zh?'推荐线路':'Suggested line') }}</span>
    <strong>{{ lineDisplayLabel(best.line) }}</strong>
    <small>{{ reason }}</small>
    <small v-if="selected!==best.line.id">{{ zh?'仅供参考，如需切换请在上方选择。':'Select the line above to switch. No automatic changes.' }}</small>
  </aside>
</template>

<style scoped>
.line-suggestion{margin:0 0 6px;border-radius:12px;padding:8px 10px;color:var(--text);background:color-mix(in srgb,var(--accent) 8%,transparent);font-size:12px;line-height:1.5;overflow-wrap:anywhere}
.line-suggestion span{color:var(--accent);font-weight:600;margin-right:8px}
.line-suggestion small{display:block;color:var(--muted);font-size:11px}
</style>
