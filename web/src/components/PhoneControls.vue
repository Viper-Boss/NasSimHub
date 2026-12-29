<script lang="ts">
import { ref } from 'vue'
// The call surface remounts when the selected call changes. Do not allow
// a second switch to start between the two acknowledged operations.
const switching = ref(false)
</script>
<script setup lang="ts">
import { computed, onBeforeUnmount } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowRightLeft, Pause, Play } from '@lucide/vue'
import { writeJSON } from '../api/client'
import type { CallSession } from '../api/types'
import { callState, requestActiveCallRefresh } from '../state/call'
import { lineForKey, lineLabel } from '../state/workspace'
import { phoneWords } from '../i18n/phoneWords'

const props = defineProps<{session:CallSession}>()
const { locale } = useI18n()
const w = computed(() => phoneWords(locale.value))
const original = props.session.id
const originalLine = props.session.line_id
const originalTime = props.session.created_at
const current = computed(() => !props.session.held_by_me && props.session.control_state==='owned' && props.session.phase==='active')
const waiting = computed(() => callState.sessions.filter(s => s.waiting_for_me && s.phase==='ringing' && s.line_id!==originalLine))
const held = computed(() => callState.sessions.filter(s => s.held_by_me && s.phase==='active'))
const pending = ref(false)
const open = ref(false)
const offered = ref(false)
const message = ref('')
const target = ref('')
const disabled = computed(() => pending.value || switching.value || callState.busy)
const validTarget = computed(() => (offered.value ? /^\d{6}$/ : /^[1-8]\d{2,3}$/).test(target.value))
let timer:ReturnType<typeof setTimeout>|undefined
const abort = new AbortController()
let disposed=false
onBeforeUnmount(()=>{disposed=true;clearTimeout(timer);abort.abort()})
function name(s:CallSession) {
  const line = lineForKey(s.line_id)
  return line ? lineLabel(line) : s.line_id
}
function send(id:string,action:string,value='',completeSwitch=false){
  return writeJSON('/api/v1/calls/'+encodeURIComponent(id)+'/handoff','POST',
    {action, ...(value ? {target:value} : {})},200,completeSwitch?undefined:abort.signal,action==='desk'?26000:5000)
}
function canResume(s:CallSession){
  if(!s.id || !s.line_id || !s.local_hold || !s.held_by_me || s.phase!=='active')return false
  if(current.value)return !!props.session.local_hold && s.line_id!==originalLine && s.id!==original
  return props.session.phase==='active' && !!props.session.held_by_me &&
    !callState.sessions.some(c=>c.control_state==='owned'&&!c.held_by_me)
}
async function command(action:'hold'|'resume'|'offer'|'invite'|'desk'|'withdraw', id=original) {
  const live=callState.session
  if(disposed||disabled.value||!original||!originalLine||live?.id!==original||
    live.line_id!==originalLine||live.created_at!==originalTime||live.phase!=='active'||
    props.session.id!==original||props.session.line_id!==originalLine)return
  const resume=action==='resume' ? held.value.find(c=>c.id===id) : undefined
  if(action==='resume' && (!resume || !canResume(resume)))return
  if(action!=='resume' && !current.value)return
  if(current.value && (live.control_state!=='owned' || live.held_by_me))return
  if(!current.value && !live.held_by_me)return
  if(action==='hold' && !live.local_hold)return
  if((action==='desk'||action==='invite') && !validTarget.value)return
  if(!['hold','resume','withdraw'].includes(action) && !live.media_available)return
  const swap=!!resume&&current.value
  if(swap && !live.local_hold)return
  const destinationLine=resume?.line_id
  const destinationTime=resume?.created_at
  if(swap)switching.value=true
  pending.value=true
  message.value=''
  let paused=false
  try {
    if(swap){
      const result=await send(original,'hold','',true) as {state?:string}
      if(result?.state!=='hold')throw new Error('Hold unconfirmed')
      paused=true
      // Refresh events may select another call or unmount this component.
      // Only resume the exact authorized held call, never the new selection.
      if(!callState.sessions.some(c=>c.id===id && c.line_id===destinationLine && c.created_at===destinationTime &&
           c.phase==='active' && c.held_by_me && c.local_hold))throw new Error('Target changed')
    }
    await send(id,action,['invite','desk'].includes(action)?target.value:'',swap)
    if(disposed)return
    if(action==='hold'||action==='resume'){clearTimeout(timer);offered.value=false;target.value='';open.value=false}
    if(action==='offer'){
      offered.value=true
      target.value=''
      clearTimeout(timer)
      timer=setTimeout(()=>{ offered.value=false;target.value='';message.value='' },90000)
    }
    if(action==='withdraw'){clearTimeout(timer);offered.value=false;target.value='';open.value=false}
    if(action==='invite'){target.value='';message.value=w.value.sent}
  } catch {
    if(!disposed)message.value=paused?w.value.switchFailed:w.value.failed
    else if(paused && callState.sessions.some(s=>s.id===original && s.line_id===originalLine && s.created_at===originalTime))callState.error=w.value.switchFailed
  }
  finally {
    try {await requestActiveCallRefresh()}
    catch {if(!disposed&&!message.value)message.value=w.value.failed}
    finally {pending.value=false;if(swap)switching.value=false}
  }
}
</script>
<template>
  <section v-if="current || held.length" class="pbx" aria-live="polite">
    <p v-for="s in waiting" :key="s.id" class="waiting">{{ w.waiting }} · {{ name(s) }} · {{ w.waitHint }}</p>
    <div class="buttons">
      <button v-if="current && session.local_hold" type="button" :disabled="disabled" :title="w.help" @click="command('hold')"><Pause :size="15"/>{{ w.hold }}</button>
      <button v-for="s in held" :key="s.id" type="button" :disabled="disabled||!canResume(s)" @click="command('resume',s.id)">
        <Play :size="15"/>{{ current?w.switch:w.resume }} · {{ name(s) }}
      </button>
      <button v-if="current && session.media_available" type="button" :disabled="disabled" :aria-expanded="open" @click="open=!open"><ArrowRightLeft :size="15"/>{{ w.more }}</button>
    </div>
    <p v-if="current && !session.local_hold">{{ w.unavailable }}</p>
    <p v-else-if="current && (waiting.length||open)">{{ w.help }}</p>
    <form v-if="open&&current" @submit.prevent="command(offered?'invite':'desk')">
      <p v-if="offered">{{ w.hint }}</p>
      <div class="buttons">
        <input v-model="target" inputmode="numeric" :disabled="disabled" :maxlength="offered?6:4" :aria-label="offered?w.code:w.extension" :placeholder="offered?w.code:w.extension" autocomplete="off"/>
        <button type="submit" :disabled="disabled||!validTarget">{{ offered?w.invite:w.desk }}</button>
        <button type="button" :disabled="disabled" @click="command(offered?'withdraw':'offer')">{{ offered?w.cancel:w.offer }}</button>
      </div>
    </form>
    <p v-if="message||pending">{{ pending?w.busy:message }}</p>
  </section>
</template>
<style scoped>
.pbx{display:grid;gap:6px;width:100%;margin-block:4px 10px;flex-shrink:0}
.buttons{display:flex;justify-content:center;align-items:center;flex-wrap:wrap;gap:6px}
button,input{min-height:40px;border:1px solid var(--border);border-radius:12px;color:var(--text);background:var(--surface-subtle);padding:6px 11px}
button{display:flex;align-items:center;gap:5px;cursor:pointer;font-size:13px}
button:disabled{opacity:.55;cursor:default}
button:hover:not(:disabled),button[aria-expanded=true]{color:var(--accent-strong);border-color:var(--accent)}
input{width:120px;font-size:16px}
p{font-size:12px;color:var(--muted-strong);line-height:1.55;margin:4px 0;text-align:center}
.waiting{color:var(--warning)}
</style>
