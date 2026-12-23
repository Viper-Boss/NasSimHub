<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import type { RouteLocationRaw } from 'vue-router'
import { Cpu, History, MessageSquareText, Phone, Search, UsersRound, X } from '@lucide/vue'
import {
  bootstrapResource,
  callsResource,
  capabilityReason,
  contactsResource,
  displayPhoneNumber,
  ensureSearchData,
  lineLabel,
  threadsResource
} from '../state/workspace'
import { formatRelativeDate, primaryPhone } from '../utils/format'
import { messageComposeRoute, messageThreadRoute } from '../router/messageRoute'
import OverlayDialog from './OverlayDialog.vue'
import SearchField from './SearchField.vue'

const router = useRouter()
const { t } = useI18n()
const query = ref('')
const open = ref(false)

const normalized = computed(() => query.value.trim().toLocaleLowerCase())
const digits = computed(() => normalized.value.replace(/\D/g, ''))

const contactResults = computed(() =>
  contactsResource.data
    .filter(contact => {
      if (!normalized.value) return false
      return (
        contact.display_name.toLocaleLowerCase().includes(normalized.value) ||
        (digits.value.length > 0 &&
          contact.phones.some(phone => phone.number.replace(/\D/g, '').includes(digits.value)))
      )
    })
    .slice(0, 4)
)

const threadResults = computed(() =>
  threadsResource.data
    .filter(thread => {
      if (!normalized.value) return false
      return (
        (thread.contact_name || '').toLocaleLowerCase().includes(normalized.value) ||
        (digits.value.length > 0 && thread.peer.replace(/\D/g, '').includes(digits.value)) ||
        (thread.last_content || '').toLocaleLowerCase().includes(normalized.value)
      )
    })
    .slice(0, 4)
)

const callResults = computed(() =>
  callsResource.data
    .filter(call => {
      if (!normalized.value) return false
      return (
        (call.display_name || '').toLocaleLowerCase().includes(normalized.value) ||
        (digits.value.length > 0 && call.remote_number.replace(/\D/g, '').includes(digits.value))
      )
    })
    .slice(0, 4)
)
const deviceResults = computed(() => {
  if (!normalized.value) return []
  return (bootstrapResource.data?.lines ?? []).filter(line =>
    Boolean(line.id) && !line.module_only &&
    ([line.model, line.device_name, lineLabel(line)].some(value => value?.toLocaleLowerCase().includes(normalized.value)) ||
      (digits.value.length > 0 && line.phone_number.replace(/\D/g, '').includes(digits.value)))
  ).slice(0, 4)
})
const composePath = messageComposeRoute({ recipient: '', name: '', lineKey: '' })
const showCompose = computed(() =>
  !capabilityReason('message') &&
  (!normalized.value || t('dashboard.newMessage').toLocaleLowerCase().includes(normalized.value))
)

const loading = computed(
  () =>
    contactsResource.status === 'loading' ||
    threadsResource.status === 'loading' ||
    callsResource.status === 'loading'
)
const hasResults = computed(
  () => contactResults.value.length + threadResults.value.length + callResults.value.length +
    deviceResults.value.length > 0 || showCompose.value
)

function activate(): void {
  open.value = true
  void ensureSearchData()
}

function close(): void {
  open.value = false
  query.value = ''
}

async function go(to: RouteLocationRaw): Promise<void> {
  close()
  await router.push(to)
}

function onShortcut(event: KeyboardEvent): void {
  if (event.defaultPrevented || !(event.ctrlKey || event.metaKey) || event.key.toLowerCase() !== 'k') return
  event.preventDefault()
  activate()
}

onMounted(() => document.addEventListener('keydown', onShortcut))
onBeforeUnmount(() => document.removeEventListener('keydown', onShortcut))
</script>

<template>
  <div class="global-search">
    <button type="button" class="global-search__trigger" :aria-label="t('shell.globalSearch')" :title="t('shell.globalSearch')" aria-keyshortcuts="Control+K Meta+K" @click="activate">
      <Search :size="18" aria-hidden="true" />
      <span>{{ t('shell.globalSearch') }}</span><kbd aria-hidden="true">Ctrl K</kbd>
    </button>
  </div>
  <OverlayDialog :open="open" :label="t('shell.globalSearch')" initial-focus="#workspace-search input" @close="close">
    <div id="workspace-search" class="global-search__body">
      <header>
        <SearchField v-model="query" :placeholder="t('shell.globalSearchPlaceholder')" :label="t('shell.globalSearch')" />
        <button class="icon-button" type="button" :aria-label="t('common.close')" @click="close"><X :size="18" /></button>
      </header>
      <button v-if="showCompose" class="global-search__result" type="button" @click="go(composePath)">
        <span><MessageSquareText :size="15" />{{ t('dashboard.newMessage') }}</span>
      </button>
      <div v-if="loading && !hasResults" class="global-search__status">
        {{ t('shell.searching') }}
      </div>

      <template v-if="contactResults.length">
        <div class="search-group-label">
          <UsersRound :size="15" />{{ t('shell.contacts') }}
        </div>
        <button
          v-for="contact in contactResults"
          :key="contact.id"
          class="global-search__result"
          type="button"
          @click="go({ name: 'contacts', params: { contactId: contact.id } })"
        >
          <span>{{ contact.display_name }}</span>
          <small>{{ primaryPhone(contact.phones) }}</small>
        </button>
      </template>

      <template v-if="threadResults.length">
        <div class="search-group-label">
          <MessageSquareText :size="15" />{{ t('shell.messages') }}
        </div>
        <button
          v-for="thread in threadResults"
          :key="thread.key"
          class="global-search__result"
          type="button"
          @click="go(messageThreadRoute(thread.key))"
        >
          <span>{{ thread.contact_name || displayPhoneNumber(thread.peer, thread.line_id) }}</span>
          <small>{{ thread.last_content || displayPhoneNumber(thread.peer, thread.line_id) }}</small>
        </button>
      </template>

      <template v-if="callResults.length">
        <div class="search-group-label">
          <History :size="15" />{{ t('shell.calls') }}
        </div>
        <button
          v-for="call in callResults"
          :key="call.id"
          class="global-search__result"
          type="button"
          @click="go({ name: 'calls', query: { selected: call.id } })"
        >
          <span>
            <Phone :size="14" />{{
              call.display_name || displayPhoneNumber(call.remote_number, call.line_id)
            }}
          </span>
          <small>{{ formatRelativeDate(call.started_at) }}</small>
        </button>
      </template>

      <template v-if="deviceResults.length">
        <div class="search-group-label"><Cpu :size="15" />{{ t('settings.devices') }}</div>
        <button v-for="line in deviceResults" :key="line.id" class="global-search__result" type="button" @click="go({ name: 'settings', params: { section: 'devices' }, query: { device: line.id } })">
          <span>{{ lineLabel(line) }}</span>
        </button>
      </template>
      <div v-if="normalized && !loading && !hasResults" class="global-search__status">
        {{ t('shell.noSearchResults') }}
      </div>
    </div>
  </OverlayDialog>
</template>

<style scoped>
.global-search { container-type: inline-size; }
.global-search__trigger { display: flex; min-height: 42px; width: 100%; min-width: 0; align-items: center; gap: 9px; padding-inline: 12px; border: 1px solid var(--border); border-radius: var(--radius-md); color: var(--muted-strong); background: var(--surface-subtle); text-align: start; }
.global-search__trigger span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.global-search__trigger kbd { margin-inline-start: auto; padding-inline: 5px; border: 1px solid var(--border); border-radius: 5px; white-space: nowrap; font-size: .72rem; }
.global-search__body { padding: 12px; }
.global-search__body header { display: flex; align-items: center; gap: 8px; margin-block-end: 8px; }
.global-search__body .search-field { flex: 1; min-width: 0; }
@container (max-width: 165px) {
  .global-search__trigger kbd { display: none; }
}
@media (max-width: 860px) {
  .shell-header .global-search { display: block; width: 42px; flex: 0 0 42px; }
  .global-search__trigger { display: grid; min-width: 42px; justify-content: center; padding-inline: 0; }
  .global-search__trigger :is(span, kbd) { display: none; }
}
</style>
