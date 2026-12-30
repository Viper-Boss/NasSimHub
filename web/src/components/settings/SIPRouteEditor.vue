<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { CalendarClock, ArrowUp, Trash2 } from '@lucide/vue'
import { previewSIPRoute, type SIPExtension, type SIPLineRoute, type SIPPreview, type SIPSchedule, type SIPRingRule } from '../../api/sip'
import { sipText } from '../../i18n/sipMessages'
import { invalidSchedule } from '../../utils/householdCalls'
import SelectControl from '../SelectControl.vue'

const props=defineProps<{route:SIPLineRoute;phones:SIPExtension[];active?:SIPPreview;saved?:SIPLineRoute;running:boolean}>()
const emit=defineEmits<{change:[value:SIPSchedule|undefined]}>()
const {locale}=useI18n()
const w=(s:string)=>sipText(locale.value,s)
const schedule=computed(()=>props.route.schedule)
const date=ref('')
const at=ref('')
const busy=ref(false)
const error=ref(false)
const result=ref<SIPPreview>()
let seq=0
const choices=(items:Record<string,string>)=>Object.entries(items).map(([value,label])=>({value,label:w(label)}))
const days=computed(()=>choices({all:'Every day',weekday:'Weekdays',weekend:'Weekends',holiday:'Holidays'}))
const actions=computed(()=>choices({silent:'Do not disturb',normal:'Use base route',subset:'Only selected extensions'}))
const destinations:Record<string,string>={mailbox:'Send to voicemail',manual:'Keep ringing on other devices'}
const candidates=computed(()=>[...props.route.ring,...(props.route.fallback||[])])
function phone(n:string) {
  return [n,props.phones.find(e=>e.number===n)?.name].filter(Boolean).join(' ')
}
function describe(plan:SIPPreview, route?:SIPLineRoute) {
  const rule=route?.schedule?.rules[plan.rule-1]
  return rule ? '#'+plan.rule+' · '+rule.name+' · '+actions.value.find(a=>a.value===rule.mode)?.label :
    plan.rule ? w('Scheduled route') : w('Base route')
}
function update(change:Partial<SIPSchedule>){
  if(schedule.value)emit('change',{...schedule.value,...change})
}
function add(){
  const rules=schedule.value?.rules||[]
  if(rules.length>=16)return
  const rule:SIPRingRule={name:w('Night')+' '+(rules.length+1),day:'all',start:'22:00',end:'07:00',mode:'silent'}
  emit('change',{zone:Intl.DateTimeFormat().resolvedOptions().timeZone||'UTC',...schedule.value,rules:[...rules,rule]})
}
function edit(index:number,changes:Partial<SIPRingRule>){
  update({rules:schedule.value?.rules.map((r,i)=>i===index?{...r,...changes}:r)})
}
function reorder(index:number,remove=false){
  const rules=schedule.value?.rules.slice()||[]
  const [r]=rules.splice(index,1)
  if(!remove&&r)rules.splice(index-1,0,r)
  if(!rules.length)emit('change',undefined)
  else update({rules})
}
function changeMode(i:number,value:string){
  const mode=value as SIPRingRule['mode']
  edit(i,{mode,members:mode==='subset'?[]:undefined})
}
function toggle(i:number,n:string){
  const members=schedule.value?.rules[i]?.members||[]
  edit(i,{members:members.includes(n)?members.filter(m=>m!==n):[...members,n]})
}
function addDate(){
  if(!date.value||schedule.value?.holidays?.includes(date.value))return
  update({holidays:[...(schedule.value?.holidays||[]),date.value].sort()})
  date.value=''
}
const invalid=computed(()=>invalidSchedule(props.route))
function reset(){seq++;busy.value=false;result.value=undefined;error.value=false}
watch([()=>props.route,at],reset,{deep:true,flush:'sync'})
watch(()=>!!schedule.value,()=>{at.value=''})
onBeforeUnmount(reset)
async function preview(){
  reset()
  const request=seq
  busy.value=true
  try{
    const plan=await previewSIPRoute(props.route,at.value)
    if(seq===request&&plan.line_id===props.route.line_id)result.value=plan
  }catch{if(seq===request)error.value=true}
  finally{if(seq===request)busy.value=false}
}
</script>

<template>
  <section class="schedule">
    <header><strong><CalendarClock :size="17"/> {{w('Ring schedule')}}</strong>
      <button type="button" class="secondary-button" :disabled="(schedule?.rules.length||0)>=16" @click="add">+ {{w('Add rule')}}</button>
    </header>
    <div v-if="active" class="plan">
      <small>{{running?w('Active now'):w('Saved plan · gateway disconnected')}} · {{active.local}} {{active.zone}}</small>
      <b>{{describe(active,saved)}}</b>
      <span>{{active.stages.map(group=>group.join(' + ')).join(' → ') || w('No desk phones ring')}}</span>
    </div>
    <template v-if="schedule">
      <small>{{w('First match wins. Overnight windows use the starting date. Equal times cover the full day. Holidays replace weekdays and weekends.')}}</small>
      <div class="fields">
        <label>{{w('Time zone (IANA)')}}<input :value="schedule.zone" maxlength="64" placeholder="Asia/Shanghai" @change="update({zone:($event.target as HTMLInputElement).value.trim()})"/></label>
        <label>{{w('Holiday dates')}}<input type="date" v-model="date"/></label>
        <button type="button" class="secondary-button" :disabled="!date||(schedule.holidays?.length||0)>=128" @click="addDate">{{w('Add date')}}</button>
      </div>
      <div v-if="schedule.holidays?.length" class="choices">
        <button v-for="h in schedule.holidays" :key="h" class="secondary-button" type="button" :aria-label="w('Remove date')+' '+h" @click="update({holidays:schedule.holidays?.filter(d=>d!==h)})">{{h}} ×</button>
      </div>
      <article v-for="(rule,i) in schedule.rules" :key="i">
        <div class="row">
          <b>#{{i+1}}</b><input :aria-label="w('Rule name')" :value="rule.name" maxlength="24" @input="edit(i,{name:($event.target as HTMLInputElement).value})"/>
          <button class="icon-button" type="button" :aria-label="w('Move earlier')" :disabled="!i" @click="reorder(i)"><ArrowUp :size="16"/></button>
          <button class="icon-button" type="button" :aria-label="w('Delete rule')" @click="reorder(i,true)"><Trash2 :size="16"/></button>
        </div>
        <div class="fields">
          <label>{{w('Days')}}<SelectControl :label="w('Days')" :options="days" :model-value="rule.day" @update:model-value="edit(i,{day:$event as SIPRingRule['day']})"/></label>
          <label>{{w('Start')}}<input type="time" :value="rule.start" @input="edit(i,{start:($event.target as HTMLInputElement).value})"/></label>
          <label>{{w('End')}}<input type="time" :value="rule.end" @input="edit(i,{end:($event.target as HTMLInputElement).value})"/></label>
          <label>{{w('Action')}}<SelectControl :label="w('Action')" :options="actions" :model-value="rule.mode" @update:model-value="changeMode(i,$event)"/></label>
        </div>
        <div v-if="rule.mode==='subset'" class="choices">
          <label v-for="n in [...new Set([...candidates,...(rule.members||[])])]" :key="n">
            <input class="ui-check" type="checkbox" :checked="rule.members?.includes(n)" @change="toggle(i,n)"/>{{phone(n)}} {{!candidates.includes(n)?w('Outside route'):''}}
          </label>
        </div>
        <small v-if="rule.mode==='silent'">{{w('Mute desk phones and disable auto-answer. Other devices may answer manually.')}}</small>
      </article>
    </template>
    <small v-if="invalid" role="alert">{{w('Check names, times, holiday dates and selected phones.')}}</small>
    <div class="fields">
      <label v-if="schedule">{{w('Try a local time or leave blank for now')}}<input type="datetime-local" v-model="at"/></label>
      <button class="secondary-button" type="button" :disabled="busy||invalid" @click="preview">{{w('Preview unsaved route')}}</button>
    </div>
    <p v-if="error" role="alert">{{w('Cannot preview. Check the route, time zone and local time.')}}</p>
    <div v-if="result" class="plan" aria-live="polite">
      <small>{{w('Preview only')}} · {{result.local}} {{result.zone}}</small>
      <b>{{describe(result,route)}}</b>
      <span v-for="(stage,i) in result.stages" :key="i">{{i*result.seconds}}–{{(i+1)*result.seconds}} s · {{stage.map(phone).join(' + ')}}</span>
      <span v-if="!result.stages.length">{{w('No desk phones ring')}}</span>
      <span>→ {{w(destinations[result.no_answer]||'Follow the global assistant')}}</span>
    </div>
  </section>
</template>

<style scoped>
.schedule,article,.plan{display:grid;gap:10px;min-width:0}
.schedule{border-block:1px solid var(--border);padding-block:16px;font-size:13px}
article,.plan{padding:12px;border-radius:12px;background:var(--surface-subtle);overflow-wrap:anywhere}
header,.row,.choices,strong,.choices label{display:flex;align-items:center;gap:8px}
header,.choices{flex-wrap:wrap}
header{justify-content:space-between}
.row input{flex:1}
.fields{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,165px),1fr));align-items:end;gap:10px}
.fields label{display:grid;min-width:0;gap:5px}
input:not([type=checkbox]){min-width:0;width:100%;font-size:14px;border:1px solid var(--border);border-radius:9px;color:var(--text);background:var(--surface);padding:8px}
small,.fields label{font-size:12px;line-height:1.55;color:var(--muted-strong)}
.plan{border-inline-start:3px solid var(--accent)}
.plan b,strong{color:var(--accent-strong)}
[role=alert]{color:var(--warning)}
button{justify-content:center}
</style>
