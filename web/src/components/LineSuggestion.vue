<script setup lang="ts">
import { computed, watch, ref } from 'vue'
import { getHubData } from '../api/hubExtras'
import { sessionState } from '../state/session'
import type { AssetBook } from '../utils/simAssets'
import { useI18n } from 'vue-i18n'
import type { LineSummary } from '../api/types'
import { lineDisplayLabel } from '../utils/lineIdentity'
import { suggestionCopy } from '../i18n/lineSuggestion'
import { suggestLine } from '../utils/lineSuggestion'

const props=defineProps<{lines:LineSummary[]; occupied:ReadonlySet<string>; target:string; selected:string}>()
const {locale}=useI18n()
const text=computed(()=>suggestionCopy(locale.value))
const emit=defineEmits<{choose:[id:string]}>()
const cards=ref<AssetBook['cards']>([])
const zone=ref('')
const now=ref(Date.now())
watch(()=>[sessionState.status,sessionState.role,sessionState.userID],(_,__,clean)=>{
  cards.value=[]; zone.value=''
  if(sessionState.status!=='authenticated'||sessionState.role!=='admin')return
  let active=true
  const timer=window.setInterval(()=>{now.value=Date.now()},30000)
  clean(()=>{active=false;window.clearInterval(timer)})
  void Promise.all([getHubData<AssetBook>('sim-assets',{cards:[],stations:[]}),getHubData('ops',{zone:''})])
    .then(([book,ops])=>{if(active&&Array.isArray(book.value.cards)){cards.value=book.value.cards;zone.value=ops.value.zone}})
    .catch(()=>{/* Keep the unprivileged, live-only ranking. */})
},{immediate:true})
const best=computed(()=>{
  let hour=-1
  try{hour=Number(new Intl.DateTimeFormat('en-GB',{timeZone:zone.value,hour:'2-digit',hourCycle:'h23'}).format(now.value))}catch{/* time rules disabled */}
  return suggestLine(props.lines,props.occupied,props.target,{cards:cards.value,selected:props.selected,hour,now:now.value})
})
const reason=computed(()=>{
  const row=best.value
  if(!row)return ''
  const labels=text.value
  return [
    row.backup?labels.backup:'',row.prefix?labels.prefix:'',row.timed?labels.time:'',
    row.homeMatch?labels.prefer+' '+row.carrier:'',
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
    <button v-if="selected!==best.line.id" class="secondary-button" type="button" @click="emit('choose',best.line.id)">{{text.choose}}</button>
  </aside>
</template>

<style scoped>
.line-suggestion{margin:0 0 6px;border-radius:12px;padding:8px 10px;color:var(--text);background:color-mix(in srgb,var(--accent) 8%,transparent);font-size:12px;line-height:1.5;overflow-wrap:anywhere}
.line-suggestion span{color:var(--accent);font-weight:600;margin-right:8px}
.line-suggestion small{display:block;color:var(--muted);font-size:11px}
</style>
