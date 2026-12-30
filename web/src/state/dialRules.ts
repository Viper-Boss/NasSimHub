import { computed, ref, shallowRef, watch, type Ref } from 'vue'
import { writeJSON, fixtureMode } from '../api/client'
import { sessionState } from './session'
import { bootstrapResource } from './workspace'
import { chooseRule, type PrefixRule, type RuleBook } from '../utils/dialRules'

const empty = (): RuleBook => ({ revision: 0, contacts: {}, prefixes: [] })
export const ruleBook = shallowRef<RuleBook>(empty())
export const ruleState = ref<'loading' | 'ready' | 'error'>('loading')
let generation = 0
let inflight: Promise<boolean> | undefined
const scope = computed(() => JSON.stringify([sessionState.status, sessionState.userID, sessionState.allowedLineIDs]))
watch(scope, () => {
  generation++
  ruleBook.value = empty()
  ruleState.value = 'loading'
  inflight = undefined
}, { flush: 'sync' })

export async function loadRules(change?: { revision: number; prefixes: PrefixRule[] }) {
  if (sessionState.status !== 'authenticated') return false
  if (!change && inflight) return inflight
  if (fixtureMode) {
    if (change) ruleBook.value = { ...change, contacts: {}, revision: change.revision + 1 }
    ruleState.value = 'ready'
    return true
  }
  const seq = ++generation
  ruleState.value = 'loading'
  const input = change ? { action: 'replace', ...change } : { action: 'read' }
  inflight = writeJSON('/api/v1/dial-rules', 'POST', input, 200).then(value => {
    if (seq !== generation) return false
    const book = value as RuleBook
    if (!book?.contacts || !Array.isArray(book.prefixes) || !Number.isSafeInteger(book.revision)) {
      throw new Error('Invalid line preferences')
    }
    ruleBook.value = book
    ruleState.value = 'ready'
    return true
  }).catch(() => {
    if (seq === generation) ruleState.value = 'error'
    return false
  }).finally(() => { if (seq === generation) inflight = undefined })
  return inflight
}

export function useDialRules(number: Ref<string>, preferred: Ref<string>, active: Ref<boolean>, selected: Ref<string>) {
  watch([active, scope], ([on]) => { if (on) void loadRules() }, { immediate: true })
  // Keep the normalization region independent from the rule's target SIM.
  const rule = computed(() => {
    const info = bootstrapResource.data
    const region = info?.lines.find(l => l.id === info.line_settings.default_line_id)?.home_country_iso ||
      info?.lines[0]?.home_country_iso || ''
    return chooseRule(ruleBook.value, number.value, region, preferred.value)
  })
  const reviewed = ref(false)
  const issue = computed(() => {
    if (!active.value || !number.value.trim()) return ''
    if (ruleState.value !== 'ready') return ruleState.value
    if (rule.value.conflict) return 'conflict'
    if (rule.value.id && selected.value !== rule.value.id) return 'different'
    return ''
  })
  watch([number, selected, active, issue, () => rule.value.id, () => ruleBook.value.revision],
    () => { reviewed.value = false }, { flush: 'sync' })
  const blocked = computed(() => Boolean(issue.value) && !reviewed.value)
  function confirm() { if (issue.value && issue.value !== 'loading') reviewed.value = true }
  return { rule, issue, confirm, blocked }
}
