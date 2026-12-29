<script setup lang="ts">
import { computed, onMounted, ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { Plus, X, Trash2, ArrowDownUp, ChevronRight } from '@lucide/vue'
import { gateway, writeJSON } from '../api/client'
import { parseContactResponse } from '../api/normalize'
import type { Contact } from '../api/types'
import { toolsCopy } from '../i18n/contactTools'
import { bootstrapResource, refreshContacts } from '../state/workspace'
import { loadRules, ruleBook } from '../state/dialRules'
import { validDialPrefix, type PrefixRule } from '../utils/dialRules'
import { lineDisplayLabel, lineTagFallback } from '../utils/lineIdentity'
import { contactPages, displayContactPhone, duplicateGroups, previewMerge } from '../utils/contactReview'
import { showSuccess } from '../state/feedback'
import { sessionState } from '../state/session'
import OverlayDialog from './OverlayDialog.vue'
import BaseAvatar from './BaseAvatar.vue'
import SelectControl from './SelectControl.vue'
const emit = defineEmits<{ close: []; merged:[contact:Contact] }>()
const { t, locale } = useI18n()
const text = computed(() => toolsCopy(locale.value))
const tab = ref<'merge'|'rules'>('merge')
const busy = ref(false)
const loadError = ref(false)
const error = ref('')
const contacts = shallowRef<Contact[]>([])
const duplicates = computed(() => duplicateGroups(contacts.value))
const keep = ref('')
const other = ref('')
const primary = computed(() => contacts.value.find(c=>c.id===keep.value))
const second = computed(() => contacts.value.find(c=>c.id===other.value))
const preview = computed(() => primary.value && second.value ? previewMerge(primary.value,second.value) : undefined)
const lines = computed(() => bootstrapResource.data?.lines || [])
const rules = ref<PrefixRule[]>([])
const revision = ref(-1)
const owner = sessionState.userID
function lineLabel(id:string) {
  return lineTagFallback(lines.value.find(line=>line.id===id),id)
}
function contactLabel(c:Contact) {
  return c.display_name + ' · ' + (c.phones[0] ? displayContactPhone(c.phones[0]) : '')
}
const options = computed(() => contacts.value.map(c => ({value:c.id, label:contactLabel(c)})))
const lineOptions = computed(() => lines.value.map(l=>({value:l.id, label:lineDisplayLabel(l)})))
function ruleOptions(id:string) {
  if (!id || lines.value.some(line=>line.id===id)) return lineOptions.value
  return [{value:id,label:lineLabel(id)+' · '+t('lines.deviceOfflineNoSwitch'),disabled:true},...lineOptions.value]
}
function choose(group: Contact[]) {
  keep.value = group[0]?.id || ''
  other.value = group[1]?.id || ''
  error.value = ''
}
async function reload() {
  if (busy.value) return
  busy.value=true
  loadError.value=false
  error.value=''
  revision.value=-1
  keep.value=''
  other.value=''
  try {
    const [list, ok] = await Promise.all([
      contactPages(cursor=>gateway.listContacts({ cursor, limit: 200 })),
      loadRules()
    ])
    if (owner!==sessionState.userID) return
    contacts.value=list
    if (ok) {
      revision.value=ruleBook.value.revision
      rules.value=ruleBook.value.prefixes.map(item=>({...item}))
    }
  } catch { loadError.value=true }
  finally { busy.value=false }
}
onMounted(reload)

async function merge() {
  const a=primary.value, b=second.value
  if (!a || !b || !preview.value || preview.value.invalid || busy.value || owner!==sessionState.userID) return
  busy.value=true
  error.value=''
  try {
    const result = parseContactResponse(await writeJSON('/api/v1/contacts/batch','PATCH',{
      action:'merge', contacts:[a,b].map(c=>({id:c.id,revision:c.revision}))
    },200))
    if (owner!==sessionState.userID) return
    await Promise.all([refreshContacts(),loadRules()])
    showSuccess(text.value.done)
    emit('merged',result)
  } catch { error.value=text.value.failed }
  finally { busy.value=false }
}
async function save() {
  if (busy.value || revision.value<0 || owner!==sessionState.userID) return
  const prefixes=rules.value.map(r=>({ prefix:r.prefix.trim(),line_id:r.line_id }))
  if (prefixes.some(r=>!validDialPrefix(r.prefix)||!r.line_id) ||
      new Set(prefixes.map(r=>r.prefix)).size!==prefixes.length) {
    error.value=text.value.error; return
  }
  busy.value=true
  error.value=''
  if (await loadRules({revision:revision.value,prefixes})) {
    showSuccess(text.value.saved)
    emit('close')
  } else error.value=text.value.changed
  busy.value=false
}
</script>
<template>
  <OverlayDialog :open="true" :label="text.title" size="large" @close="!busy && emit('close')">
    <section class="organize" :aria-busy="busy">
      <header><h2>{{text.title}}</h2><button type="button" class="icon-button" :disabled="busy" :aria-label="t('common.close')" @click="emit('close')"><X :size="18"/></button></header>
      <nav>
        <button v-for="id of (['merge','rules'] as const)" :key="id" type="button" :disabled="busy" :aria-pressed="tab===id" @click="tab=id;error=''">{{text[id]}}</button>
      </nav>
      <p v-if="busy" role="status">{{ t('common.loading') }}</p>
      <div v-if="error || loadError || (!busy && tab==='rules' && revision<0)" class="field-error" role="alert">
        {{error || text.failed}}
        <button type="button" class="secondary-button" :disabled="busy" @click="reload">{{t('common.refresh')}}</button>
      </div>
      <template v-if="tab==='merge' && !loadError && !busy">
        <p>{{ text.scan }} · {{ contacts.length }} · {{ duplicates.length }} {{text.found}}</p>
        <div v-if="duplicates.length" class="groups">
          <button v-for="(group,i) of duplicates" :key="i" type="button" :title="text.more" @click="choose(group)">
            <BaseAvatar :name="group[0]!.display_name" :src="group[0]!.avatar" />
            <span>{{group.map(c=>c.display_name).join(' · ')}}<small>{{group.map(c=>c.phones[0] ? displayContactPhone(c.phones[0]) : '').join(' / ')}}</small></span>
            <ChevronRight :size="16"/>
          </button>
        </div>
        <p v-else>{{ text.empty }}</p>
        <div class="pair">
          <label>{{text.keep}}
            <SelectControl v-model="keep" :options="options.filter(o=>o.value!==other)" :label="text.keep" :placeholder="text.choose"/>
          </label>
          <button class="icon-button" type="button" :aria-label="text.swap" @click="choose([second!,primary!])" :disabled="!second||!primary"><ArrowDownUp :size="16"/></button>
          <label>{{text.remove}}
            <SelectControl v-model="other" :options="options.filter(o=>o.value!==keep)" :label="text.remove" :placeholder="text.choose"/>
          </label>
        </div>
        <article v-if="preview && primary && second">
          <div class="identity"><BaseAvatar :name="primary.display_name" :src="primary.avatar||second.avatar"/><strong>{{primary.display_name}}{{preview.favorite?' ★':''}}</strong></div>
          <p v-for="p in preview.phones" :key="p.id">{{displayContactPhone(p)}} · {{p.label}}</p>
          <p v-if="preview.notes" class="notes">{{preview.notes}}</p>
          <p v-if="preview.line">{{text.line}} · {{lineLabel(preview.line)}}</p>
          <strong v-if="preview.lineConflict">{{text.lineConflict}}</strong>
          <strong v-if="preview.avatarConflict">{{text.avatarConflict}}</strong>
          <strong v-if="preview.duplicatePhone">{{text.duplicatePhone}}</strong>
          <p>{{text.warning}}</p>
          <p v-if="preview.invalid" class="field-error">{{text.invalid}}</p>
          <button v-else type="button" class="primary-button" @click="merge">{{text.confirm}}</button>
        </article>
        <RouterLink :to="{ name:'settings',params:{section:'contacts'} }" @click="emit('close')">{{text.transfer}} →</RouterLink>
      </template>
      <template v-if="tab==='rules' && !busy && revision>=0">
        <p>{{text.own}} · {{text.help}}</p>
        <div v-for="(rule,i) in rules" :key="i" class="rule">
          <input v-model="rule.prefix" maxlength="16" inputmode="tel" :aria-label="text.prefix" placeholder="+86"/>
          <SelectControl v-model="rule.line_id" :options="ruleOptions(rule.line_id)" :label="text.select" :placeholder="text.select"/>
          <button type="button" class="icon-button" :aria-label="t('common.delete')" @click="rules.splice(i,1)"><Trash2 :size="16"/></button>
        </div>
        <footer>
          <button type="button" class="secondary-button" :disabled="rules.length>=64" @click="rules.push({prefix:'',line_id:''})"><Plus :size="15"/>{{text.add}}</button>
          <button type="button" class="primary-button" @click="save">{{t('common.save')}}</button>
        </footer>
      </template>
    </section>
  </OverlayDialog>
</template>
<style scoped>
.organize{display:grid;gap:14px;padding:clamp(14px,3vw,24px);max-height:82dvh;overflow:auto;overflow-wrap:anywhere;grid-template-columns:minmax(0,1fr)}
header,footer,.identity,nav,.groups button{display:flex;align-items:center;gap:10px}
header,footer{justify-content:space-between;flex-wrap:wrap}
h2,p{margin:0}
h2{font-size:1.14rem}
nav,article,.groups button{background:var(--surface);border:1px solid var(--border);border-radius:14px;padding:5px}
nav button{flex:1;border:0;background:none;color:var(--muted);padding:10px;font-weight:650;border-radius:10px}
nav button[aria-pressed=true]{background:var(--accent-soft);color:var(--accent-strong)}
p,label,.notes,small{font-size:.85rem;color:var(--muted);line-height:1.65}
label,input,.groups button{width:100%;min-width:0}
input{min-height:42px;border:1px solid var(--border);border-radius:10px;background:var(--surface);color:var(--text);padding:8px}
.groups{max-height:185px;overflow:auto}
.groups button{margin-bottom:5px;text-align:start;padding:10px;color:var(--text)}
.groups button span{flex:1}
.groups button:hover{background:var(--accent-soft)}
small,strong{display:block}
.rule,.pair{display:grid;grid-template-columns:minmax(80px,27%) minmax(0,1fr) auto;gap:8px;align-items:center}
.pair{grid-template-columns:minmax(0,1fr) auto minmax(0,1fr);align-items:end}
article{padding:14px;display:grid;gap:8px}
.notes{white-space:pre-wrap}
a{font-size:.88rem;color:var(--accent-strong)}
@media(max-width:560px){.pair{grid-template-columns:minmax(0,1fr);gap:4px}.pair button{justify-self:center}}
</style>
