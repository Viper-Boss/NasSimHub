<script setup lang="ts">
import {assistantWord,type AssistantKey} from '../../i18n/assistant'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Message } from '../../api/types'
import { analyzeSms, type SmsCategory } from '../../utils/smsInsight'
import { canAssistSms, correctSms, setSmsAssistant, smsCorrections, smsOverride, smsTopicLabel, smsTopics } from './smsAssistant'
import { smsSummary } from './smsSummary'
import SelectControl from '../../components/SelectControl.vue'

const props = defineProps<{ message: Message }>()
const { locale, t } = useI18n()
const say=(key:AssistantKey)=>assistantWord(locale.value,key)
const open = ref(false)
const line = computed(() => props.message.line_id)
const corrections = computed(() => smsCorrections(line.value))
const correction = computed(() => corrections.value?.get(props.message.id))
const category = computed(() => smsOverride(line.value)?.(props.message.id, props.message.content) ?? analyzeSms(props.message.content).category)
const categories: SmsCategory[] = [...smsTopics, 'scam', 'normal']
const label = (key: SmsCategory) => smsTopicLabel(key, locale.value, t)
const summary = computed(() => {
  if (!open.value || !corrections.value || analyzeSms(props.message.content).code) return
  return smsSummary(props.message.content, category.value)
})
watch([line, () => props.message.id], () => { open.value = false })
watch(corrections, active => { if (!active) open.value = false })
function review(event: Event) {
  const original = (event.currentTarget as HTMLElement).closest('.message-bubble')?.querySelector<HTMLElement>('[data-sms-original]')
  original?.focus({ preventScroll: true })
  original?.scrollIntoView({ block: 'center' })
}
</script>

<template>
  <div v-if="message.direction === 'incoming' && canAssistSms(line)" class="sms-assistant">
    <button type="button" :aria-expanded="open" :class="{ warning: corrections && category === 'scam' }" @click="open = !open">
      {{ say('local_categories_summary') }}
      <template v-if="corrections"> · {{ label(category) }}{{ correction ? (say('edited')) : '' }}</template>
    </button>
    <section v-if="open">
      <template v-if="!corrections">
        <div>{{ say('analyze_incoming_texts_on_this_line_in_this_t') }}</div>
        <button type="button" @click="setSmsAssistant(line, true)">{{ say('enable_for_this_line') }}</button>
      </template>
      <template v-else>
        <div v-if="category === 'scam'" class="warning">{{ say('check_with_the_official_service_before_sendin') }}</div>
        <label>
          {{ say('correct_this_category') }}
          <SelectControl :model-value="correction || ''" :label="say('correct_this_category')"
            :options="[{value:'', label:say('automatic')},...categories.map(key=>({value:key,label:label(key)}))]"
            @update:model-value="correctSms(line, message.id, $event)" />
        </label>
        <template v-if="summary">
          <dl v-if="summary.bill">
            <dt>{{ say('amount_due') }}</dt><dd>{{ summary.amount || (say('check_original')) }}</dd>
            <dt>{{ say('due_date') }}</dt><dd>{{ summary.due || (say('check_original')) }}</dd>
          </dl>
          <ul v-if="summary.excerpts.length">
            <li v-for="(excerpt, index) in summary.excerpts" :key="index">{{ excerpt }}</li>
          </ul>
          <button type="button" @click="review">{{ say('check_original_text') }}</button>
        </template>
        <div>{{ say('local_rules_may_misclassify_texts') }}</div>
        <button type="button" @click="setSmsAssistant(line, false)">{{ say('disable_and_clear_edits_for_this_line') }}</button>
      </template>
    </section>
  </div>
</template>

<style scoped>
.sms-assistant { font-size: .8125rem; line-height: 1.6; overflow-wrap: anywhere; }
section { padding: .6rem 0; border-block: 1px solid var(--border); }
button { background: none; border: 0; padding: .35rem 0; color: var(--accent-strong); cursor: pointer; font: inherit; }
button:hover { text-decoration: underline; }
.warning { color: var(--danger); }
label { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem; }
dl { display: grid; grid-template-columns: auto 1fr; gap: .25rem .75rem; }
dd { margin: 0; font-weight: 600; }
ul { padding-inline-start: 1.2rem; margin: .5rem 0; }
</style>
