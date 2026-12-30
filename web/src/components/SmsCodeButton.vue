<script setup lang="ts">
import { libraryText } from '../i18n/smsLibrary'
import {codeExpiry,liveCode,statedLifetime} from '../utils/otpLifetime'
import { computed,ref,watch,onBeforeUnmount,onMounted } from 'vue'
import { Check, Copy } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
const props = defineProps<{ code: string; source?: string; when?: string;timestamp?:string;content?:string;showCode?:boolean }>()
const { t,locale } = useI18n()
const emit=defineEmits<{copied:[]}>()
const now=ref(Date.now())
const hidden=ref(false)
const until=computed(()=>codeExpiry(props.content||'',props.timestamp||''))
const explicit=computed(()=>statedLifetime(props.content||'') > 0)
const valid=(clock:number)=>!props.timestamp||liveCode(until.value,props.timestamp,clock)
const timeLeft=computed(()=>{
 if (!explicit.value) return libraryText(locale.value,'unknownValidity')
 const seconds=Math.ceil((until.value-now.value)/1000)
 return props.timestamp&&seconds>0?Math.floor(seconds/60)+':'+String(seconds%60).padStart(2,'0'):props.when
})
let tick:number|undefined
function restart(){
 window.clearInterval(tick);now.value=Date.now();hidden.value=false
 if(props.timestamp&&valid(now.value))tick=window.setInterval(refresh,1000)
}
function refresh(){
 now.value=Math.max(now.value,Date.now())
 if(!valid(now.value)){
  window.clearInterval(tick)
  copied.value=''
 }
}
onMounted(()=>{
 restart()
 document.addEventListener('visibilitychange',refresh)
 window.addEventListener('pageshow',refresh)
})
watch(()=>[props.timestamp,props.code],restart)
const copied = ref('')
const failed = ref(false)
const busy = ref(false)
let reset: ReturnType<typeof setTimeout> | undefined
let mounted = true
onBeforeUnmount(() => {
  window.clearInterval(tick)
  document.removeEventListener('visibilitychange',refresh)
  window.removeEventListener('pageshow',refresh)
  mounted = false
  clearTimeout(reset)
})
async function copy(): Promise<void> {
  refresh()
  if (busy.value||!valid(now.value)) return
  if(hidden.value){hidden.value=false;return}
  clearTimeout(reset)
  const code = props.code
  failed.value = false
  copied.value = ''
  busy.value = true
  try {
    if (!navigator.clipboard?.writeText) throw new Error('Clipboard unavailable')
    await navigator.clipboard.writeText(code)
    if (mounted && props.code === code && valid(Math.max(now.value,Date.now()))) {
      copied.value = code
      hidden.value=!!props.timestamp
      emit('copied')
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
    <small v-if="!valid(now)">{{libraryText(locale,explicit ? 'expired' : 'codeHidden')}}</small>
    <button v-else type="button" class="sms-code-copy"  :disabled="busy" :aria-label="[t('homesim.codeTitle'), source, when].filter(Boolean).join(' · ')" @click.stop="copy">
      <template v-if="hidden">{{libraryText(locale,'reveal')}}</template>
      <template v-else-if="source">
        <span>{{ source }}</span>
        <code>{{ code }}</code>
        <small>{{ copied === code ? t('homesim.copied') : timeLeft }}</small>
      </template>
      <template v-else>
      <code v-if="showCode">{{code}}</code>
      <small v-if="timestamp">{{ timeLeft }}</small>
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
