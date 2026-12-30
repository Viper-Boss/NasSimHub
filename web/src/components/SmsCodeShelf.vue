<script setup lang="ts">
import { libraryText } from '../i18n/smsLibrary'
import { codeExpiry,liveCode } from '../utils/otpLifetime'
import { computed, ref, watch, onBeforeUnmount,onMounted } from 'vue'
import { ChevronRight, KeyRound, Trash2, X } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import { loadMoreThreads, messageResources, threadsPagination } from '../state/workspace'
import type { MessageThread, Message } from '../api/types'
import { gateway } from '../api/client'
import { collectCodeSuggestions, type BrandIndex } from '../utils/smsInsight'
import { formatRelativeDate } from '../utils/format'
import { groupedPhone } from '../utils/homesimDisplay'
import { requestConfirmation } from '../state/confirmation'
import InfiniteScrollTrigger from './InfiniteScrollTrigger.vue'
import ListItemStatusRail from './ListItemStatusRail.vue'
import SmsCodeButton from './SmsCodeButton.vue'
import OverlayDialog from './OverlayDialog.vue'
const props = defineProps<{ threads: MessageThread[]; lineFilter?: string; selectedKey?: string; brands?: BrandIndex }>()
const emit = defineEmits<{ select: [threadKey: string]; deleted: [threadKeys: string[]];vault:[] }>()
const { t,locale } = useI18n()
const clock=ref(Date.now())
const copiedIDs=ref(new Set<string>())
let timer:number
function refreshClock(){if(!document.hidden)clock.value=Math.max(clock.value,Date.now())}
onMounted(()=>{
 timer=window.setInterval(refreshClock,1000)
 document.addEventListener('visibilitychange',refreshClock)
 window.addEventListener('pageshow',refreshClock)
})
onBeforeUnmount(()=>{
 window.clearInterval(timer)
 document.removeEventListener('visibilitychange',refreshClock)
 window.removeEventListener('pageshow',refreshClock)
})
const expanded = ref(false)
const showPast = ref(false)
const scanCancelled = ref(false)
function closeHistory(): void {
  if (scanning.value) cancelScan()
  expanded.value = false
  showPast.value = false
}
function openThread(threadKey: string): void {
  closeHistory()
  emit('select', threadKey)
}
const scannedThreads = ref<MessageThread[]>([])
const scanned = ref<Record<string, { data: Message[] }>>({})
const scanning = ref(false)
const scanError = ref('')
const scanComplete = ref(false)
const scannedCount = ref(0)
let generation = 0
const dismissed = ref(new Set<string>())
const codes = computed(() => {
  const threads = new Map([...scannedThreads.value, ...props.threads].map(thread => [thread.key, thread]))
  const messages: Record<string, { data: Message[] }> = { ...scanned.value }
  for (const key of threads.keys()) {
    const loaded = messageResources[key]?.data
    if (loaded?.length) messages[key] = { data: [...loaded, ...(messages[key]?.data || [])] }
  }
  return collectCodeSuggestions([...threads.values()], messages, props.lineFilter, Infinity, true, props.brands)
    .filter(item => !dismissed.value.has(item.key))
})
const timed=computed(()=>codes.value.map(item=>({...item,expiry:codeExpiry(item.content,item.timestamp)})))
const available = computed(() => timed.value.filter(item => liveCode(item.expiry, item.timestamp, clock.value)))
const history = computed(() => showPast.value ? timed.value : available.value)
const recent=computed(()=>timed.value.filter(item=>!copiedIDs.value.has(item.key)&&liveCode(item.expiry,item.timestamp,clock.value)).slice(0,3))
function cancelScan(): void {
  generation++
  if (scanning.value) scanCancelled.value = true
  scanning.value = false
}
function resetScan(): void {
  cancelScan()
  scanCancelled.value = false
  scannedThreads.value = []
  scanned.value = {}
  scanComplete.value = false
  scanError.value = ''
  scannedCount.value = 0
}
watch(() => props.lineFilter, resetScan)
// A completed scan must never resurrect a conversation removed from the inbox.
watch(() => props.threads, (next, previous) => {
  if (!scanning.value && !scannedThreads.value.length) return
  const keys = new Set(next.map(thread => thread.key))
  if (previous.some(thread => !keys.has(thread.key))) resetScan()
})
onBeforeUnmount(cancelScan)
async function scanAll(): Promise<void> {
  if (scanning.value || deleting.value) return
  scanCancelled.value = false
  const run = ++generation
  scanning.value = true; scanComplete.value = false; scanError.value = ''; scannedCount.value = 0
  scannedThreads.value = []; scanned.value = {}
  try {
    let cursor: string | undefined
    const seenCursors = new Set<string>()
    do {
      const page = await gateway.listThreads({ limit: 100, cursor })
      if (run !== generation) return
      for (const thread of page.items) {
        if (props.lineFilter && props.lineFilter !== 'all' && thread.line_id !== props.lineFilter) continue
        const messages: Message[] = []
        let messageCursor: string | undefined
        const seenMessages = new Set<string>()
        do {
          const result = await gateway.listMessages({ line_id: thread.line_id, peer: thread.peer, limit: 100, cursor: messageCursor })
          if (run !== generation) return
          messages.push(...result.items)
          scannedCount.value += result.items.length
          // Bound memory use without silently calling partial results complete.
          if (scannedCount.value > 100000) throw new Error(t('homesim.scanLimit'))
          messageCursor = result.meta?.has_more ? result.meta.next_cursor : undefined
          if (result.meta?.has_more && (!messageCursor || seenMessages.has(messageCursor))) throw new Error(t('homesim.invalidCursor'))
          if (messageCursor) seenMessages.add(messageCursor)
        } while (messageCursor)
        scanned.value[thread.key] = { data: messages }
        scannedThreads.value.push(thread)
      }
      cursor = page.meta?.has_more ? page.meta.next_cursor : undefined
      if (page.meta?.has_more && (!cursor || seenCursors.has(cursor))) throw new Error(t('homesim.invalidCursor'))
      if (cursor) seenCursors.add(cursor)
    } while (cursor)
    scanComplete.value = true
  } catch (error) {
    if (run === generation) scanError.value = error instanceof Error ? error.message : t('homesim.scanFailed')
  } finally { if (run === generation) scanning.value = false }
}
const clearing = ref(false)
// Clear only the current view. A code-bearing thread can also contain ordinary SMS.
async function clearCodes(): Promise<void> {
  if (clearing.value) return
  const source = codes.value
  if (!source.length) return
  const confirmed = await requestConfirmation({
    title: t('homesim.clearCodesTitle'),
    message: t('homesim.clearCodesMessage', { count: new Set(source.map(item => item.threadKey)).size }),
    confirmLabel: t('homesim.clearCodesConfirm'),
    tone: 'danger'
  })
  if (!confirmed) return
  clearing.value = true
  try {
    cancelScan()
    dismissed.value = new Set([...dismissed.value, ...source.map(item => item.key)])
  } finally {
    clearing.value = false
  }
}

const deleting = ref(false)
const deleteError = ref('')
async function deleteAllCodes(): Promise<void> {
  if (!gateway.deleteVerificationCodes || deleting.value || (props.lineFilter && props.lineFilter !== 'all')) return
  deleting.value = true
  deleteError.value = ''
  try {
    const confirmed = await requestConfirmation({
      title: t('homesim.deleteCodesTitle'),
      message: t('homesim.deleteCodesMessage'),
      confirmLabel: t('homesim.deleteAllCodes'),
      tone: 'danger'
    })
    if (!confirmed) return
    resetScan()
    const threadKeys = await gateway.deleteVerificationCodes()
    emit('deleted', threadKeys)
  } catch (error) {
    deleteError.value = error instanceof Error ? error.message : t('homesim.deleteCodesFailed')
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <section class="sms-code-shelf" :aria-label="t('homesim.codes')">
    <header>
      <button type="button" class="vault-title" aria-haspopup="dialog" @click="emit('vault')"><KeyRound :size="15" /><strong>{{libraryText(locale,'vault')}}</strong></button>
      <button type="button" class="text-button" aria-haspopup="dialog" @click="expanded = true">
        {{ t('homesim.allCodes', { count: codes.length }) }}<ChevronRight :size="14" />
      </button>
      <slot name="actions" />
    </header>
    <div v-if="recent.length" class="recent-codes">
      <SmsCodeButton v-for="item in recent" :key="item.key"
        :code="item.code" :content="item.content" :timestamp="item.timestamp" @copied="copiedIDs.add(item.key)" :source="item.source" :when="formatRelativeDate(item.timestamp)"
        :title="item.previewOnly ? t('homesim.previewScope') : item.source"
      />
    </div>
  </section>

  <OverlayDialog :open="expanded" :label="t('homesim.codes')" @close="closeHistory">
    <section class="code-history">
      <header>
        <h2>{{ t('homesim.codes') }}</h2>
        <button type="button" class="icon-button" :aria-label="t('common.close')" @click="closeHistory">
          <X :size="18" />
        </button>
      </header>
      <p>{{ t('homesim.codeScope') }}</p>
      <div class="code-history__tools">
        <button v-if="!scanComplete && !scanning" type="button" class="secondary-button" :disabled="deleting" @click="scanAll">
          {{ t('homesim.scanCodes') }}
        </button>
        <template v-if="scanning">
          <span role="status">{{ t('homesim.scanningCodes') }} {{ scannedCount }}</span>
          <button type="button" class="text-button" @click="cancelScan">{{ t('common.cancel') }}</button>
        </template>
        <span v-else-if="scanComplete" role="status">{{ t('homesim.scanDone') }} · {{ scannedCount }} {{ t('homesim.scannedMessages') }}</span>
        <span v-else-if="scanCancelled" role="status">{{ t('homesim.scanCancelled') }}</span>
        <p v-if="scanError" class="field-error" role="alert">{{ scanError }}</p>
      </div>
      <div class="item-list sms-code-shelf__list">
        <div
          v-for="item in history"
          :key="item.key"
          class="list-item sms-code-shelf__item"
          :class="{ 'is-selected': item.threadKey === selectedKey }"
        >
          <button
            type="button"
            class="list-item__content sms-code-shelf__identity"
            :aria-current="item.threadKey === selectedKey ? 'true' : undefined"
            :title="item.previewOnly ? t('homesim.previewScope') : item.source"
            @click="openThread(item.threadKey)"
          >
            <strong>{{ item.source }}</strong>
            <code v-if="!copiedIDs.has(item.key)&&liveCode(item.expiry,item.timestamp,clock)">{{ item.code }}</code>
            <small>{{ groupedPhone(item.peer) }}</small>
          </button>
          <ListItemStatusRail :date="formatRelativeDate(item.timestamp)" :date-time="item.timestamp">
            <SmsCodeButton :code="item.code" :content="item.content" :timestamp="item.timestamp" @copied="copiedIDs.add(item.key)" />
          </ListItemStatusRail>
        </div>
        <button v-if="timed.length > available.length" type="button" class="text-button code-history__past" :aria-expanded="showPast" @click="showPast=!showPast">
          {{ libraryText(locale,'pastCodes') }} · {{ timed.length - available.length }} · {{ libraryText(locale,showPast ? 'collapse':'showAll') }}
        </button>
        <p v-if="!codes.length && !scanning" class="sms-code-shelf__empty">{{ t('homesim.noCodes') }}</p>
        <InfiniteScrollTrigger
          v-if="!scanning && !scanComplete"
          :has-more="threadsPagination.hasMore"
          :loading="threadsPagination.loadingMore"
          :error="threadsPagination.error"
          :loading-label="t('messages.loading')"
          :retry-label="t('common.retry')"
          @load="loadMoreThreads"
        />
      </div>
      <footer>
        <button v-if="codes.length" type="button" class="text-button" :disabled="clearing || deleting" @click="clearCodes">{{ t('homesim.clearCodes') }}</button>
        <button v-if="!lineFilter || lineFilter === 'all'" type="button"
          class="secondary-button sms-code-shelf__delete"
          :disabled="deleting || !gateway.deleteVerificationCodes"
          :title="!gateway.deleteVerificationCodes ? t('homesim.deleteCodesUnavailable') : undefined"
          @click="deleteAllCodes">
          <Trash2 :size="16" aria-hidden="true" />{{ t('homesim.deleteAllCodes') }}
        </button>
        <p v-if="deleteError" class="field-error" role="alert">{{ deleteError }}</p>
      </footer>
    </section>
  </OverlayDialog>
</template>

<style scoped>
.sms-code-shelf { padding: 0 12px; }
.sms-code-shelf header, .code-history header, .code-history footer, .code-history__tools {
  display: flex;
  gap: 8px;
  align-items: center;
}
.vault-title{background:none;border:0;padding:0;cursor:pointer;display:flex;align-items:center;gap:4px;color:var(--accent-strong);min-height:32px;white-space:nowrap}
.sms-code-shelf header { flex-wrap:wrap;min-height: 40px; font-size: .85rem; }
.sms-code-shelf header > svg { color: var(--accent-strong); }
.sms-code-shelf .text-button { display: inline-flex; align-items: center; margin-inline-start: auto; font-size: .78rem; min-height: 36px; }
.recent-codes { display: grid; grid-auto-flow: column; grid-auto-columns: minmax(0, 1fr); gap: 7px; padding-bottom: 12px; }
.code-history { display: flex; flex-direction: column; max-height: calc(100dvh - max(var(--mobile-nav-height), 60px)); }
.code-history header { padding: 12px 18px 0; justify-content: space-between; }
.code-history h2 { font-size: 1.1rem; }
.code-history__past { width:100%; padding:12px; min-height:44px; color:var(--accent-strong) }
.code-history > p, .code-history__tools { padding: 2px 18px 10px; color: var(--muted); font-size: .81rem; }
.code-history footer, .code-history__tools { flex-wrap: wrap; }
.code-history footer { padding: 12px 16px; justify-content: space-between; border-top: 1px solid var(--border); }
.code-history .item-list { flex: auto; overscroll-behavior: contain; }
.sms-code-shelf__delete { color: var(--danger); }
.sms-code-shelf__identity { color: var(--text); background: transparent; text-align: start; }
.sms-code-shelf__identity:focus-visible { outline-offset: -2px; }
.sms-code-shelf__identity code { color: var(--accent-strong); font-size: 1.1rem; letter-spacing: .05em; user-select: text; }
.sms-code-shelf__empty { padding: 14px 18px; font-size: .875rem; color: var(--muted); }
.sms-code-shelf__list :deep(.sms-code-action) { justify-content: flex-end; }
.sms-code-shelf__list :deep(.sms-code-error) { max-width: 12ch; overflow-wrap: anywhere; }
@media (max-height: 630px) {
  .recent-codes { display: none; }
}
</style>
