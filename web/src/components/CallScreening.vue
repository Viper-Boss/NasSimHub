<script setup lang="ts">
import { screeningWord } from '../i18n/callScreening'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { phoneList, type ScreeningRules } from '../api/hubOps'
import SelectControl from './SelectControl.vue'

defineProps<{ready:boolean}>()
const rules = defineModel<ScreeningRules>({required:true})
const { locale } = useI18n()
const kinds = computed(() => (['spam','fraud','marketing'] as const)
  .map(value => ({value,label:screeningWord(locale.value,value)})))
const directory = ref('')
watch(rules, value => { directory.value = value.directory.join('\n') }, { immediate:true })
function updateDirectory(event: Event) {
  directory.value = (event.target as HTMLTextAreaElement).value
  rules.value.directory = phoneList(directory.value)
}
function setLookup(event: Event) {
  rules.value.lookup = (event.target as HTMLInputElement).checked
  if (!rules.value.lookup) rules.value.rejectRemote = false
}
</script>

<template>
  <div class="screening">
    <strong>{{screeningWord(locale, 'title')}}</strong>
    <p>{{screeningWord(locale, 'priority')}}</p>
    <label>{{screeningWord(locale, 'directory')}}
      <textarea :value="directory" rows="3" @input="updateDirectory" />
    </label>
    <div v-for="(mark,i) in rules.marks" :key="i" class="mark">
      <input v-model.trim="mark.number" type="tel" pattern="\+?[0-9]{3,20}" required :aria-label="screeningWord(locale, 'number')">
      <SelectControl v-model="mark.kind" :label="screeningWord(locale, 'category')" :options="kinds" compact />
      <button type="button" class="text-button" @click="rules.marks.splice(i,1)">{{screeningWord(locale, 'remove')}}</button>
    </div>
    <button type="button" class="secondary-button" :disabled="rules.marks.length>=500"
      @click="rules.marks.push({number:'',kind:'spam'})">{{screeningWord(locale, 'add')}}</button>
    <label class="check"><input v-model="rules.rejectLocal" class="ui-check" type="checkbox">{{screeningWord(locale, 'rejectLocal')}}</label>
    <label class="check"><input :checked="rules.lookup" :disabled="!ready&&!rules.lookup" type="checkbox" class="ui-check" @change="setLookup">{{screeningWord(locale, 'lookup')}}</label>
    <p>{{screeningWord(locale, 'privacy')}}</p>
    <small v-if="!ready">{{screeningWord(locale, 'provider')}}</small>
    <label v-if="rules.lookup" class="check"><input v-model="rules.rejectRemote" class="ui-check" type="checkbox">{{screeningWord(locale, 'rejectRemote')}}</label>
  </div>
</template>

<style scoped>
.screening{display:grid;gap:10px;min-width:0;overflow-wrap:anywhere}
.screening label{display:grid;gap:6px}
.screening label.check{display:flex;align-items:center;gap:8px}
.screening p,.screening small{font-size:13px;line-height:1.6;margin:0;opacity:.8}
.screening textarea,.mark input{min-width:0;max-width:100%;border:1px solid var(--border);border-radius:8px;padding:8px;background:var(--surface);color:inherit;font:inherit}
.mark{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,8em) auto;gap:6px;align-items:center}
@media(max-width:860px){.mark{grid-template-columns:minmax(0,1fr) auto}.mark input{grid-column:1/-1}}
</style>
