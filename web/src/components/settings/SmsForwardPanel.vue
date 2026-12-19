<script setup lang="ts">
import { computed, defineAsyncComponent, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  AlertCircle, BellRing, CheckCircle2, ChevronRight, Globe, MessageSquareText,
  Plus, Radio, RefreshCw, Save, Send, ShieldCheck, Trash2, X
} from '@lucide/vue'
import { sessionState } from '../../state/session'
import { loadTelegramUnits, telegramResource } from '../../state/workspace'
import { ApiError } from '../../api/types'
import {
  fixtureMode, getForwarderSettings, saveForwarderSettings, testForwarderChannel,
  type ForwarderChannel, type ForwarderSettings
} from '../../api/client'
import { forwardingCopy } from './forwardingCopy'
import {
  forwarderKinds, isNknDisabled, managedSeed, prepareForwarder, supportedSettings,
  usesWebhook, type ForwarderKind
} from './forwardingDestination'

const TelegramSettingsForm = defineAsyncComponent(() => import('../TelegramSettingsForm.vue'))
const BarkSettingsPanel = defineAsyncComponent(() => import('./BarkSettingsPanel.vue'))
const ForwardingAutomation = defineAsyncComponent(() => import('./ForwardingAutomation.vue'))
const page = ref<'destinations' | 'rules' | 'history'>('destinations')
const tabs = ['destinations','rules','history'] as const
const routingOpened = ref(false)
function openTest(id: string) {
  if (!isAdmin.value || busy.value || !settings.value?.forwarders.some(channel => channel.id === id)) return
  page.value = 'destinations'
  open({ kind: 'channel', id })
}
const { t, locale } = useI18n()
const copy = computed(() => forwardingCopy(locale.value))
const isAdmin = computed(() => sessionState.role === 'admin')
const settings = ref<ForwarderSettings | null>(null)
const maxChannels = ref(8)
const runtimeReady = ref(false)
const loading = ref(false)
const loadError = ref('')
const error = ref('')
const notice = ref('')
const reloadRequired = ref(false)
const childBusy = ref(false)
const search = ref('')
const draft = ref<ForwarderChannel | null>(null)
const changed = ref(false)
const confirm = ref<'delete' | 'discard' | null>(null)
type Action = 'save' | 'test' | 'delete'
const pending = ref<Action | null>(null)
const busy = computed(() => childBusy.value || !!pending.value)
type Editor = { kind: 'channel' | 'bark' | 'telegram' | 'choose'; id?: string }
const editor = ref<Editor | null>(null)
const original = computed(() => settings.value?.forwarders.find(item => item.id === editor.value?.id))
const atCapacity = computed(() => (settings.value?.forwarders.length ?? 0) >= maxChannels.value)
const bot = computed(() => telegramResource.data.find(item => item.id === editor.value?.id))
const enabledCount = computed(() => settings.value?.forwarders.filter(item => item.enabled).length ?? 0)
const needsSigningKey = computed(() => draft.value?.type === 'dingtalk' &&
  draft.value.config.secret_set && !draft.value.config.secret?.trim())
const locked = computed(() => fixtureMode || busy.value || reloadRequired.value)
const customIdentity = ref('')
const managedIdentity = computed({
  get: () => draft.value?.type === 'nkn' && draft.value.config.credential_ref === managedSeed,
  set: (managed: boolean) => {
    if (draft.value?.type === 'nkn') {
      if (managed) customIdentity.value = draft.value.config.credential_ref || ''
      draft.value.config.credential_ref = managed ? managedSeed : customIdentity.value
    }
  }
})
const query = computed(() => search.value.trim().toLocaleLowerCase())
const matches = (...parts: (string | undefined)[]) => parts.join(' ').toLocaleLowerCase().includes(query.value)
const channels = computed(() => (settings.value?.forwarders || [])
  .filter(item => matches(item.name, typeLabel(item.type), item.type)))
const bots = computed(() => telegramResource.data.filter(unit => matches('Telegram', unit.display_name, unit.assigned_username)))
const showBark = computed(() => isAdmin.value && matches('Bark', 'iPhone', copy.value.manual))
const provider = computed(() => ({
  webhook: { icon: Globe, hint: copy.value.custom },
  dingtalk: { icon: MessageSquareText, hint: copy.value.group },
  feishu: { icon: MessageSquareText, hint: copy.value.group },
  wecom: { icon: MessageSquareText, hint: copy.value.group },
  serverchan: { icon: BellRing, hint: copy.value.push },
  pushplus: { icon: BellRing, hint: copy.value.push },
  nkn: { icon: Radio, hint: copy.value.direct }
}))

function typeLabel(kind: ForwarderKind): string {
  return t('homesim.forwarder.types.' + kind)
}

const field = computed(() => {
  switch (draft.value?.type) {
    case 'dingtalk': return ['dingtalkToken', 'robotInput', 'https://oapi.dingtalk.com/robot/send?access_token=…']
    case 'wecom': return ['wecomUrl', 'robotInput', 'https://qyapi.weixin.qq.com/…']
    case 'feishu': return ['feishuUrl', 'robotInput', 'https://open.feishu.cn/…']
    case 'serverchan': return ['serverchanKey', 'serverchanKeyHint', 'HOMESIM_SERVERCHAN_KEY']
    case 'pushplus': return ['pushplusToken', 'pushplusTokenHint', 'HOMESIM_PUSHPLUS_TOKEN']
    case 'nkn': return ['nknSeed', 'nknSeedHint', 'HOMESIM_NKN_SEED']
    default: return ['webhookUrl', 'webhookUrlHint', 'https://']
  }
})

async function loadChannels() {
  if (!isAdmin.value || loading.value) return
  loading.value = true
  loadError.value = ''
  settings.value = null
  runtimeReady.value = false
  try {
    const response = await getForwarderSettings()
    if (!supportedSettings(response.settings) || !Number.isSafeInteger(response.max_channels) ||
        response.max_channels < response.settings.forwarders.length) {
      loadError.value = copy.value.invalid
      return
    }
    settings.value = response.settings
    maxChannels.value = response.max_channels
    runtimeReady.value = response.runtime_ready
  } catch {
    loadError.value = t('homesim.forwarder.loadFailed')
  } finally {
    loading.value = false
  }
}

function refresh() {
  if (busy.value || loading.value || editor.value) return
  notice.value = ''
  void loadChannels()
  void loadTelegramUnits(true)
}

function open(next: Editor | null) {
  if (busy.value) return
  changed.value = false
  error.value = ''
  notice.value = ''
  reloadRequired.value = false
  customIdentity.value = ''
  draft.value = null
  confirm.value = null
  editor.value = next
  if (next?.kind === 'channel' && original.value) {
    const existing = original.value
    const config = { ...existing.config }
    delete config.webhook_url
    delete config.secret
    draft.value = { ...existing, events: [...existing.events], config }
  }
}

function close() {
  if (busy.value) return
  if (draft.value && changed.value && !reloadRequired.value) {
    confirm.value = 'discard'
    return
  }
  const reload = reloadRequired.value
  open(null)
  if (reload) void loadChannels()
}

function finishTelegram() {
  childBusy.value = false
  open(null)
}

function add(kind: ForwarderKind) {
  if (!isAdmin.value || !settings.value || atCapacity.value || busy.value) return
  open({ kind: 'channel' })
  draft.value = {
    id: 'fw-' + Array.from(crypto.getRandomValues(new Uint32Array(4)), n => n.toString(16).padStart(8, '0')).join(''),
    name: typeLabel(kind), type: kind, enabled: false, events: ['sms'],
    config: kind === 'nkn' ? { credential_ref: managedSeed } : {}
  }
}

watch(draft, (value, old) => {
  if (!value || value !== old || busy.value) return
  changed.value = true
  confirm.value = null
  notice.value = ''
  if (!reloadRequired.value) error.value = ''
}, { deep: true, flush: 'sync' })

function testFailure(cause: unknown) {
  // Do not echo a transport error that could contain the destination or token.
  if (!(cause instanceof ApiError) || !cause.status) return copy.value.unknownTest
  if (cause.message.includes('Test result unavailable')) return copy.value.unknownTest
  if (isNknDisabled(cause.message)) return copy.value.nknOff
  if (cause.message.includes('is not set on the server')) return copy.value.missingEnv
  return copy.value.failed
}

async function commit(action: Action) {
  const current = settings.value
  const item = draft.value
  if (!isAdmin.value || locked.value || !current || !item) return
  if (confirm.value && action !== 'delete') return
  if (action === 'test' && needsSigningKey.value) return
  if (action === 'delete' && !original.value) return
  notice.value = ''
  error.value = ''
  if (action === 'delete' && confirm.value !== 'delete') { confirm.value = 'delete'; return }
  confirm.value = null
  const result = action === 'delete' ? { channel: item } : prepareForwarder(item, original.value)
  if ('issue' in result) {
    const issue = result.issue
    error.value = issue === 'robot' ? t('homesim.forwarder.robotInput') :
      issue === 'url' ? t('homesim.forwarder.invalidUrl') :
      issue === 'nknRequired' ? t('homesim.forwarder.nknRequired') : copy.value[issue]
    return
  }
  pending.value = action
  try {
    if (action === 'test') {
      await testForwarderChannel(result.channel)
      notice.value = t('homesim.forwarder.testSent')
      return
    }
    const forwarders = current.forwarders.filter(target => action !== 'delete' || target.id !== item.id)
      .map(target => target.id === item.id ? result.channel : target)
    if (action === 'save' && !editor.value?.id) forwarders.push(result.channel)
    const response = await saveForwarderSettings({ revision: current.revision, forwarders })
    if (!supportedSettings(response.settings) || response.settings.revision <= current.revision ||
        response.settings.forwarders.length !== forwarders.length ||
        !forwarders.every(target => response.settings.forwarders.some(saved =>
          saved.id === target.id && saved.type === target.type && saved.enabled === target.enabled))) {
      reloadRequired.value = true
      error.value = copy.value.unknownSave
      return
    }
    settings.value = response.settings
    runtimeReady.value = response.runtime_ready
    draft.value = null
    editor.value = null
    search.value = ''
    notice.value = action === 'delete' ? copy.value.deleted :
      !item.enabled ? copy.value.disabled : t('homesim.forwarder.saved')
  } catch (cause) {
    if (action === 'test') {
      error.value = testFailure(cause)
    } else if ((cause instanceof ApiError && cause.status === 409) ||
        (cause instanceof Error && /revision[ _]conflict/i.test(cause.message))) {
      reloadRequired.value = true
      error.value = copy.value.conflict
    } else if (cause instanceof ApiError && cause.status >= 400 && cause.status < 500) {
      error.value = copy.value.saveFailed
    } else {
      reloadRequired.value = true
      error.value = copy.value.unknownSave
    }
  } finally {
    pending.value = null
  }
}

onMounted(() => { void loadChannels(); void loadTelegramUnits() })
</script>

<template>
  <section class="forwarding" :aria-label="t('homesim.navigation.forwarding')">
    <nav v-if="isAdmin && !editor" class="routing-nav" :aria-label="t('homesim.forwarder.title')">
      <button v-for="tab in tabs" :key="tab" :disabled="busy" :aria-pressed="page === tab"
        @click="page = tab; routingOpened ||= tab !== 'destinations'">{{ copy[tab] }}</button>
    </nav>
    <ForwardingAutomation v-if="isAdmin && routingOpened" v-show="page !== 'destinations'"
      :page="page" :channels="settings?.forwarders ?? []" :loaded="!!settings" @busy="childBusy = $event" @test="openTest" />
    <template v-if="page === 'destinations'">
    <header class="targets-head">
      <div>
        <h2>{{ editor?.kind === 'choose' ? copy.choose : draft ? typeLabel(draft.type) : t('homesim.forwarder.targets') }}</h2>
        <small v-if="!editor">{{ t('homesim.navigation.forwardingHint') }}</small>
        <small v-else-if="editor.kind === 'choose'">{{ copy.chooseHelp }}</small>
      </div>
      <div v-if="!editor" class="target-actions">
        <button class="primary-button" @click="open({ kind: 'choose' })"><Plus :size="16" />{{ t('homesim.forwarder.addChannel') }}</button>
        <button class="icon-button" :disabled="loading || telegramResource.status === 'loading'" :aria-label="t('common.refresh')" :title="t('common.refresh')" @click="refresh">
          <RefreshCw :size="16" />
        </button>
      </div>
      <button v-else class="secondary-button" :disabled="busy" @click="close"><X :size="16" />{{ t('common.close') }}</button>
    </header>

    <small v-if="fixtureMode && editor?.kind !== 'bark'" class="hint">{{ t('homesim.navigation.demoHint') }}</small>
    <p v-if="notice && !editor" class="receipt" role="status"><CheckCircle2 :size="16" />{{ notice }}</p>
    <template v-if="!editor || editor.kind === 'choose'">
      <p v-if="loading || telegramResource.status === 'loading'" class="hint" role="status">{{ copy.wait }}</p>
      <p v-if="isAdmin && loadError" class="field-error" role="alert">{{ loadError }} <button class="text-button" @click="loadChannels">{{ t('common.retry') }}</button></p>
      <p v-if="['error','forbidden'].includes(telegramResource.status)" class="field-error" role="alert">
        {{ t(telegramResource.status === 'forbidden' ? 'telegram.viewForbidden' : 'telegram.loadFailed') }}
        <button class="text-button" @click="loadTelegramUnits(true)">{{ t('common.retry') }}</button>
      </p>
    </template>
    <template v-if="!editor">
      <input v-if="(isAdmin ? settings?.forwarders.length || 0 : 0) + telegramResource.data.length > 1 || search"
        v-model="search" class="target-search" type="search" :aria-label="t('common.search')" :placeholder="t('common.search')" />

      <section v-if="isAdmin && settings && (!query || channels.length)" class="target-list">
        <header class="group-head">
          <h3><Radio :size="17" />{{ copy.gateway }}</h3>
          <span class="status" :class="{ live: runtimeReady }">{{ runtimeReady ? copy.runtimeReady : copy.runtimeUnknown }}</span>
        </header>
        <div class="gateway-meta">
          <span>{{ copy.used }} <strong>{{ settings.forwarders.length }} / {{ maxChannels }}</strong></span>
          <span>{{ copy.enabled }} <strong>{{ enabledCount }}</strong></span>
          <div class="capacity" aria-hidden="true">
            <i :style="{ width: (maxChannels ? 100 * settings.forwarders.length / maxChannels : 0) + '%' }"></i>
          </div>
        </div>
        <button v-for="row in channels" :key="row.id" class="target-row" @click="open({ kind: 'channel', id: row.id })">
          <span class="target-icon"><component :is="provider[row.type].icon" :size="18" /></span>
          <span class="target-copy">
            <strong>{{ row.name || typeLabel(row.type) }}</strong>
            <small>{{ row.name && row.name !== typeLabel(row.type) ? typeLabel(row.type) : provider[row.type].hint }}</small>
          </span>
          <span class="status" :class="{ live: row.enabled && runtimeReady }">
            {{ row.enabled ? runtimeReady ? copy.enabled : copy.inactive : t('homesim.forwarder.disabled') }}
          </span>
          <ChevronRight :size="15" />
        </button>
        <div v-if="!channels.length" class="target-row">
          <span class="target-icon"><MessageSquareText :size="18" /></span>
          <span class="target-copy"><strong>{{ copy.empty }}</strong><small>{{ copy.emptyHelp }}</small></span>
        </div>
        <small v-if="settings.forwarders.length" class="privacy"><ShieldCheck :size="15" />{{ copy.overview }}</small>
      </section>

      <section v-if="telegramResource.status === 'ready' && (!query || bots.length)" class="target-list">
        <header class="group-head"><h3><Send :size="17" />Telegram</h3><small>{{ t('telegram.count', { count: telegramResource.data.length }) }}</small></header>
        <button v-for="unit in bots" :key="unit.id" class="target-row" @click="open({ kind: 'telegram', id: unit.id })">
          <span class="target-icon"><Send :size="18" /></span>
          <span class="target-copy">
            <strong>{{ unit.display_name || t('telegram.unnamed') }}</strong>
            <small>{{ [unit.assigned_username, unit.incoming_sms && t('telegram.incomingSMS'), unit.missed_calls && t('telegram.missedCalls')].filter(Boolean).join(' · ') }}</small>
          </span>
          <span class="status" :class="{ live: unit.effective_enabled }">{{ unit.effective_enabled ? copy.enabled : t('homesim.forwarder.disabled') }}</span>
          <ChevronRight :size="15" />
        </button>
        <button v-if="!bots.length" class="target-row" @click="open({ kind: 'telegram' })">
          <span class="target-icon"><Plus :size="18" /></span>
          <span class="target-copy"><strong>{{ t('telegram.newBot') }}</strong><small>{{ copy.telegramInfo }}</small></span>
          <ChevronRight :size="15" />
        </button>
      </section>

      <section v-if="showBark" class="target-list">
        <header class="group-head"><h3><BellRing :size="17" />{{ copy.manual }}</h3></header>
        <button class="target-row" @click="open({ kind: 'bark' })">
          <span class="target-icon"><BellRing :size="18" /></span>
          <span class="target-copy"><strong>Bark</strong><small>{{ copy.manualHelp }}</small></span>
          <ChevronRight :size="15" />
        </button>
      </section>
      <p v-if="query && !channels.length && !bots.length && !showBark && !loading" role="status" class="hint">{{ t('homesim.forwarder.noMatches') }}</p>
    </template>

    <template v-else-if="editor.kind === 'choose'">
      <div class="provider-choices">
        <button class="target-row" :disabled="telegramResource.status !== 'ready'" @click="open({ kind: 'telegram' })">
          <span class="target-icon"><Send :size="18" /></span>
          <span class="target-copy"><strong>Telegram</strong><small v-if="isAdmin">{{ copy.telegramInfo }}</small></span>
          <ChevronRight :size="15" />
        </button>
        <template v-if="isAdmin">
          <button v-for="kind in forwarderKinds" :key="kind" class="target-row" :disabled="!settings || atCapacity" @click="add(kind)">
            <span class="target-icon"><component :is="provider[kind].icon" :size="18" /></span>
            <span class="target-copy"><strong>{{ typeLabel(kind) }}</strong><small>{{ provider[kind].hint }}</small></span>
            <ChevronRight :size="15" />
          </button>
        </template>
      </div>
      <small v-if="isAdmin && atCapacity" class="hint">{{ copy.limit }}</small>
    </template>
    <TelegramSettingsForm v-else-if="editor.kind === 'telegram' && (!editor.id || bot)" :key="editor.id || 'new'" :unit="bot" @busy="childBusy = $event" @close="finishTelegram" />
    <BarkSettingsPanel v-else-if="isAdmin && editor.kind === 'bark'" @busy="childBusy = $event" />
    <form v-else-if="isAdmin && draft" class="destination-editor" autocomplete="off" @submit.prevent="commit('save')">
      <fieldset :disabled="busy || reloadRequired">
        <legend class="sr-only">{{ typeLabel(draft.type) }}</legend>
        <label><span>{{ t('homesim.forwarder.channelName') }}</span><input v-model="draft.name" maxlength="64" required /></label>
        <label v-if="usesWebhook(draft.type)">
          <span>{{ t('homesim.forwarder.' + field[0]) }}</span>
          <input v-model="draft.config.webhook_url" type="password" spellcheck="false" autocomplete="new-password"
            :placeholder="original?.config.webhook_url ? copy.stored : field[2]" />
          <small>{{ t('homesim.forwarder.' + field[1]) }}</small>
        </label>
        <label v-if="draft.type === 'dingtalk'">
          <span>{{ t('homesim.forwarder.dingtalkSecret') }}</span>
          <input v-model="draft.config.secret" type="password" spellcheck="false" autocomplete="new-password" placeholder="SEC…" />
          <small>{{ original?.config.secret_set ? copy.storedSecret : t('homesim.forwarder.dingtalkSecretHint') }}</small>
        </label>
        <label v-if="draft.type === 'nkn'" class="check">
          <input v-model="managedIdentity" type="checkbox" class="ui-check" />
          <span class="target-copy"><strong>{{ copy.managed }}</strong><small>{{ copy.managedHelp }}</small></span>
        </label>
        <label v-if="!usesWebhook(draft.type) && !managedIdentity">
          <span>{{ t('homesim.forwarder.' + field[0]) }}</span>
          <input v-model="draft.config.credential_ref" spellcheck="false" autocomplete="off" :placeholder="field[2]" />
          <small>{{ t('homesim.forwarder.' + field[1]) }}</small>
        </label>
        <template v-if="draft.type === 'nkn'">
          <label>
            <span>{{ t('homesim.forwarder.nknAddresses') }}</span>
            <textarea v-model="draft.config.nkn_addresses" spellcheck="false" autocomplete="off" rows="2"></textarea>
            <small>{{ t('homesim.forwarder.nknAddressesHint') }}</small>
          </label>
          <label>
            <span>{{ t('homesim.forwarder.nknTopic') }}</span>
            <input v-model="draft.config.nkn_topic" spellcheck="false" autocomplete="off" />
            <small :class="{ warn: draft.config.nkn_topic?.trim() }">{{ copy.topicPrivacy }}</small>
          </label>
        </template>
        <label class="check">
          <input v-model="draft.enabled" type="checkbox" class="ui-check" />
          <span class="target-copy"><strong>{{ copy.toggle }}</strong><small>{{ copy.privacy }}</small></span>
        </label>
      </fieldset>

      <p v-if="error" class="field-error" role="alert">
        <AlertCircle :size="16" />{{ error }}
        <button v-if="reloadRequired" type="button" class="text-button" @click="open(null); loadChannels()">{{ t('homesim.forwarder.reloadTargets') }}</button>
      </p>
      <p v-if="notice" class="receipt" role="status"><CheckCircle2 :size="16" />{{ notice }}</p>
      <div v-if="confirm" class="confirm" role="alert">
        <strong>{{ confirm === 'delete' ? copy.delete : copy.discard }}</strong>
        <div class="target-actions">
          <button class="secondary-button" type="button" @click="confirm = null">{{ t('common.cancel') }}</button>
          <button v-if="confirm === 'delete'" class="danger-button" type="button" :disabled="locked" @click="commit('delete')">{{ t('telegram.confirmDelete') }}</button>
          <button v-else class="danger-button" type="button" @click="open(null)">{{ copy.discardAction }}</button>
        </div>
      </div>
      <template v-else>
        <small>{{ needsSigningKey ? t('homesim.forwarder.savedSecretTest') : copy.testHelp }}</small>
        <div class="target-actions">
          <button class="primary-button" type="submit" :disabled="locked"><Save :size="15" />{{ t(pending === 'save' ? 'common.saving' : 'homesim.forwarder.save') }}</button>
          <button class="secondary-button" type="button" :disabled="locked || needsSigningKey" @click="commit('test')"><Send :size="15" />{{ pending === 'test' ? copy.testing : t('homesim.forwarder.test') }}</button>
          <button v-if="editor.id" class="danger-button" type="button" :disabled="locked" @click="commit('delete')"><Trash2 :size="15" />{{ t('common.delete') }}</button>
        </div>
      </template>
    </form>
    </template>
  </section>
</template>

<style scoped>
.routing-nav { display: flex; flex-wrap: wrap; gap: 5px; border-bottom: 1px solid var(--border); padding-bottom: 10px; }
.routing-nav button { flex: 0 1 auto; padding: 9px 12px; background: transparent; color: var(--muted); font-size: .85rem; border-radius: 9px; }
.routing-nav button[aria-pressed=true] { color: var(--accent-strong); background: var(--accent-soft); font-weight: 650; }
@media(max-width: 560px) { .routing-nav button { padding: 9px 6px; font-size: .79rem; flex-grow: 1; } }
.forwarding, .destination-editor, fieldset { display: grid; gap: 16px; grid-template-columns: minmax(0, 1fr); min-width: 0; }
.targets-head, .target-actions, .group-head, .gateway-meta, .confirm,
.field-error, .receipt { display: flex; align-items: center; flex-wrap: wrap; gap: 10px; }
.targets-head, .group-head, .confirm { justify-content: space-between; }
.targets-head h2 { margin: 0 0 4px; font-size: 18px; }
.forwarding small, .hint { color: var(--muted); font-size: .8rem; line-height: 1.55; }
.forwarding :is(p, h3) { margin: 0; }
.forwarding svg { flex: none; }
.target-list, .provider-choices .target-row, .destination-editor {
  border: 1px solid var(--border); border-radius: 14px; background: var(--surface); overflow: hidden;
}
.group-head { padding: 15px 18px; }
.group-head h3 { display: flex; gap: 9px; align-items: center; font-size: .94rem; font-weight: 650; }
.group-head svg { color: var(--accent); }
.gateway-meta { padding: 0 18px 15px; gap: 16px; color: var(--muted); font-size: .8rem; }
.gateway-meta strong { margin-left: 4px; color: var(--text); font-variant-numeric: tabular-nums; }
.capacity { flex: 1 1 60px; height: 5px; overflow: hidden; border-radius: 4px; background: var(--border); }
.capacity i { display: block; height: 100%; background: linear-gradient(90deg, var(--accent), var(--success)); }
.target-row { display: flex; text-align: start; align-items: center; gap: 12px; width: 100%; min-width: 0; padding: 15px 18px; color: var(--text); background: transparent; }
.target-list .target-row { border-top: 1px solid var(--border); }
button.target-row:enabled:hover { background: var(--surface-hover); }
button.target-row:focus-visible { outline-offset: -3px; }
.target-row > svg { color: var(--muted); }
.target-icon { display: grid; place-items: center; width: 36px; height: 36px; flex: none; border-radius: 11px; background: var(--accent-soft); color: var(--accent-strong); }
.target-copy { display: grid; gap: 3px; flex: 1; min-width: 0; overflow-wrap: anywhere; }
.target-copy strong { font-size: .88rem; font-weight: 600; }
.status { display: inline-flex; align-items: center; gap: 6px; font-size: .76rem; color: var(--muted); max-width: 44%; overflow-wrap: anywhere; }
.status::before { content: ''; width: 6px; height: 6px; border-radius: 50%; flex: none; background: currentColor; }
.status.live, .receipt { color: var(--success); }
.privacy, .receipt, .confirm, .field-error { padding: 12px 16px; background: var(--surface-subtle); border-radius: 10px; font-size: .85rem; }
.privacy { display: flex; align-items: center; gap: 8px; border-radius: 0; }
.forwarding .warn, .confirm { color: var(--warning-strong); }
.field-error { color: var(--danger-strong); }
.receipt { background: var(--success-soft); }
.provider-choices { display: grid; gap: 12px; grid-template-columns: repeat(auto-fit, minmax(min(100%,252px),1fr)); }
.provider-choices button:enabled:hover { border-color: var(--accent-border-strong); }
.destination-editor { padding: clamp(12px, 2vw, 20px); }
.destination-editor fieldset { margin: 0; padding: 0; border: 0; }
.destination-editor label { display: grid; gap: 7px; min-width: 0; font-size: .86rem; }
.destination-editor label.check { display: flex; align-items: center; padding: 12px; gap: 12px; border-radius: 10px; background: var(--surface-subtle); cursor: pointer; }
.destination-editor label.check:has(:checked) { background: var(--accent-soft); }
.destination-editor input:not([type=checkbox]), .destination-editor textarea, .target-search {
  min-width: 0; width: 100%; padding: 11px 12px; color: var(--text); border: 1px solid var(--border); border-radius: var(--radius-control);
  background: var(--surface-subtle); resize: vertical;
}
.target-actions .danger-button { margin-inline-start: auto; }
@media (max-width: 560px) {
  .target-row, .group-head { gap: 8px; padding: 12px; }
  .gateway-meta { padding-inline: 12px; gap: 9px; }
  .target-icon { width: 30px; height: 30px; }
  .target-actions { gap: 7px; }
  .target-actions button { padding-inline: 10px; }
  .status { max-width: 36%; }
}
</style>
