<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Cable, ChevronDown, KeyRound, Trash2 } from '@lucide/vue'
import {
  cancelDirectPairing, deleteDirectMessages, loadDirect, loadDirectMessages, probeDirect, readDirectMessages, removeDirectPeer,
  saveDirect, saveDirectPeer, startDirectPairing, type DirectMessage, type DirectPeer, type DirectStatus
} from '../../api/direct'
import { directLabels, fill } from '../../i18n/direct'
import { requestConfirmation } from '../../state/confirmation'
import { bootstrapResource, devicesResource, displayModuleLines, lineKey } from '../../state/workspace'
import { lineDisplayLabel } from '../../utils/lineIdentity'

const { locale } = useI18n()
const t = computed(() => directLabels(locale.value))
const status = ref<DirectStatus | null>(null)
const messages = ref<DirectMessage[]>([])
const unread = ref(0)
const loadError = ref('')
const error = ref('')
const busy = ref('')
const saved = ref('')
const copied = ref(false)
const code = ref('')
const now = ref(Date.now())
const form = reactive({ enabled: false, name: '', listen_port: 47820, relay: false })
// Unsaved choices per NAS; without an entry the stored ones are shown.
const drafts = reactive<Record<string, DirectPeer>>({})
let timer: ReturnType<typeof setTimeout> | undefined
let closed = false

const lines = computed(() => displayModuleLines(bootstrapResource.data?.lines || [], devicesResource.data)
  .map(line => ({ id: lineKey(line), label: lineDisplayLabel(line) })))
const pairing = computed(() => status.value?.pairing ?? null)
const minutesLeft = computed(() =>
  Math.max(0, Math.ceil((Date.parse(pairing.value?.expires_at ?? '') - now.value) / 60_000)) || 0)
const formDirty = computed(() => {
  const stored = status.value?.settings
  return !!stored && (Object.keys(form) as (keyof typeof form)[]).some(key => form[key] !== stored[key])
})

const text = (cause: unknown) => cause instanceof Error ? cause.message : String(cause)
const report = (cause: unknown) => text(cause) === 'demo' ? t.value.demo : fill(t.value.failed, { error: text(cause) })
const time = (value: string) => new Date(value).toLocaleString(locale.value)
const shown = (peer: DirectPeer) => drafts[peer.id] ?? peer

function apply(next: DirectStatus): void {
  const keep = formDirty.value
  status.value = next
  if (!keep) Object.assign(form, next.settings)
}
async function refresh(): Promise<void> {
  // Nothing read before a change was sent may overwrite its answer.
  if (busy.value) return
  const [next, inbox] = await Promise.all([loadDirect(), loadDirectMessages()])
  if (busy.value) return
  apply(next)
  messages.value = inbox.messages
  unread.value = inbox.unread
  loadError.value = ''
}
async function poll(): Promise<void> {
  clearTimeout(timer)
  now.value = Date.now()
  if (!document.hidden) await refresh().catch(cause => { loadError.value = report(cause) })
  if (!closed) timer = setTimeout(poll, status.value?.settings.enabled ? 4000 : 20_000)
}
async function act(name: string, work: () => Promise<DirectStatus | void>): Promise<boolean> {
  if (busy.value) return false
  busy.value = name
  error.value = saved.value = ''
  try {
    const next = await work()
    if (next) apply(next)
    return true
  } catch (cause) {
    error.value = report(cause)
    return false
  } finally {
    busy.value = ''
  }
}
async function save(): Promise<void> {
  if (await act('save', async () => {
    const next = await saveDirect({ ...form, name: form.name.trim(), listen_port: Number(form.listen_port) })
    Object.assign(form, next.settings)
    return next
  })) saved.value = 'settings'
}
async function join(): Promise<void> {
  if (await act('pair', () => startDirectPairing(code.value))) code.value = ''
}
async function copy(): Promise<void> {
  try {
    await navigator.clipboard.writeText(pairing.value?.code ?? '')
    copied.value = true
    setTimeout(() => { copied.value = false }, 2000)
  } catch { /* The code is on the page. */ }
}
function edit(peer: DirectPeer, change: Partial<DirectPeer>): void {
  drafts[peer.id] = { ...shown(peer), ...change }
  saved.value = ''
}
function pick(peer: DirectPeer, line: string, on: boolean): void {
  const rest = shown(peer).line_ids.filter(id => id !== line)
  edit(peer, { line_ids: on ? [...rest, line] : rest })
}
async function savePeer(peer: DirectPeer): Promise<void> {
  if (await act(peer.id, () => saveDirectPeer(shown(peer)))) {
    delete drafts[peer.id]
    saved.value = peer.id
  }
}
async function remove(peer: DirectPeer): Promise<void> {
  if (await requestConfirmation({
    title: `${t.value.remove} · ${peer.name}`, message: t.value.removeText, confirmLabel: t.value.remove, tone: 'danger'
  })) {
    if (await act(peer.id, () => removeDirectPeer(peer.id))) delete drafts[peer.id]
  }
}
async function changeInbox(work: () => Promise<void>): Promise<void> {
  if (await act('inbox', work)) await refresh().catch(() => undefined)
}
async function clear(): Promise<void> {
  if (await requestConfirmation({ title: t.value.clear, message: t.value.clearText, confirmLabel: t.value.clear, tone: 'danger' })) {
    await changeInbox(() => deleteDirectMessages())
  }
}
onMounted(poll)
onBeforeUnmount(() => { closed = true; clearTimeout(timer) })
</script>

<template>
  <div class="direct">
    <section>
      <header>
        <Cable :size="20" />
        <div><h2>{{ t.title }}</h2><p>{{ t.intro }}</p></div>
      </header>
      <p v-if="loadError" role="alert" class="notice">
        {{ loadError }} <button type="button" class="text-button" @click="poll">{{ t.retry }}</button>
      </p>
      <p v-else-if="!status" role="status">{{ t.loading }}</p>
      <form v-if="status" @submit.prevent="save">
        <label class="check">
          <input v-model="form.enabled" type="checkbox" role="switch" class="ui-switch" />
          <span><strong>{{ t.enable }}</strong><small>{{ t.enableHint }}</small></span>
        </label>
        <div class="fields">
          <label class="field"><span>{{ t.name }}</span><input v-model="form.name" maxlength="40" autocomplete="off" /><small>{{ t.nameHint }}</small></label>
          <label class="field"><span>{{ t.port }}</span><input v-model.number="form.listen_port" type="number" min="1024" max="65535" /><small>{{ t.portHint }}</small></label>
        </div>
        <label class="check">
          <input v-model="form.relay" type="checkbox" class="ui-check" />
          <span><strong>{{ t.relay }}</strong><small>{{ t.relayHint }}</small></span>
        </label>
        <div class="row">
          <button class="primary-button" :disabled="!!busy || !formDirty">{{ busy === 'save' ? t.saving : t.save }}</button>
          <small v-if="saved === 'settings' && !formDirty" role="status" class="good">{{ t.saved }}</small>
        </div>
      </form>
      <p v-if="error" role="alert" class="notice">{{ error }}</p>
    </section>

    <template v-if="status?.settings.enabled">
      <section>
        <h3>{{ t.pairTitle }}</h3>
        <p>{{ t.pairHint }}</p>
        <template v-if="pairing?.state === 'waiting'">
          <div v-if="pairing.code" class="code">
            <small>{{ t.pairCode }}</small>
            <output>{{ pairing.code }}</output>
            <button type="button" class="secondary-button" @click="copy">{{ copied ? t.copied : t.copy }}</button>
          </div>
          <p role="status" :class="{ notice: pairing.reason === 'no_dht' }">
            {{ pairing.reason === 'no_dht' ? t.pairNoDHT : t.pairWaiting }} {{ fill(t.pairLeft, { minutes: minutesLeft }) }}
          </p>
          <div class="row"><button type="button" class="secondary-button" :disabled="!!busy" @click="act('pair', cancelDirectPairing)">{{ t.cancel }}</button></div>
        </template>
        <template v-else>
          <p v-if="pairing?.state === 'done'" role="status" class="good">{{ t.pairDone }}</p>
          <p v-else-if="pairing?.state === 'failed'" role="alert" class="notice">{{ t.pairFailed[pairing.reason] ?? pairing.reason }}</p>
          <form class="row" @submit.prevent="join">
            <button type="button" class="primary-button" :disabled="!!busy" @click="act('pair', () => startDirectPairing(''))">
              <KeyRound :size="16" />{{ t.create }}
            </button>
            <label class="field code-input"><input v-model="code" :placeholder="t.codeInput" :aria-label="t.codeInput" maxlength="32" autocomplete="off" autocapitalize="characters" spellcheck="false" /></label>
            <button class="secondary-button" :disabled="!!busy || !code.trim()">{{ t.join }}</button>
          </form>
        </template>
        <details>
          <summary class="ui-disclosure-summary">{{ t.network }}<ChevronDown :size="16" class="ui-disclosure-summary__chevron" /></summary>
          <p v-if="status.error" class="notice">{{ fill(t.restarting, { error: status.error }) }}</p>
          <ul class="facts">
            <li>{{ t.dht[status.network.dht] }}</li>
            <li>{{ t.nat[status.network.nat] }}</li>
            <li>{{ status.network.ipv6 ? t.ipv6 : t.noIPv6 }}</li>
            <li>{{ status.network.nkn ? t.nkn : t.noNKN }}</li>
            <li v-if="status.network.port">{{ fill(t.portNow, { port: status.network.port }) }}</li>
          </ul>
        </details>
      </section>

      <section>
        <h3>{{ t.peers }}</h3>
        <p v-if="!status.peers.length">{{ t.none }}</p>
        <article v-for="peer in status.peers" :key="peer.id">
          <header>
            <div>
              <strong>{{ peer.name }}</strong>
              <small>{{ fill(t.check, { code: peer.check_code }) }}</small>
            </div>
            <span class="state" :class="{ on: peer.state === 'connected' && !peer.ended }">
              {{ peer.state === 'connected' ? t.paths[peer.path] ?? t.states.connected : t.states[peer.state] }}
            </span>
          </header>
          <p v-if="peer.ended" class="notice">{{ t.ended }}</p>
          <template v-else>
            <p v-if="peer.relayed && peer.state !== 'connected'">{{ t.relayed }}</p>
            <p v-if="peer.reason && peer.state !== 'connected'" class="notice">{{ t.reasons[peer.reason] ?? peer.reason }}</p>
            <p v-if="peer.waiting" class="notice">{{ fill(t.queued, { count: peer.waiting }) }}</p>
            <button type="button" class="secondary-button" :disabled="!!busy || !status.settings.enabled" @click="act('probe-'+peer.id, () => probeDirect(peer.id))">{{busy==='probe-'+peer.id?t.loading:t.probe}}</button>
            <div v-if="peer.route" class="route-sample">
              <strong>{{t.lastRoute}} · {{t.paths[peer.route.path] ?? t.carriers[peer.route.path] ?? '—'}}</strong>
              <small v-if="peer.route.round_trip_ms">{{t.roundTrip}} · {{peer.route.round_trip_ms}} ms</small>
              <small>{{time(peer.route.at)}} · {{t.switches[peer.route.reason] ?? '—'}}</small>
              <small>{{t.switched}} · {{time(peer.route.changed)}}</small>
            </div>
          </template>
          <p v-if="peer.last_seen && peer.state !== 'connected'">{{ fill(t.seen, { time: time(peer.last_seen) }) }}</p>
          <details>
            <summary class="ui-disclosure-summary">{{ t.share }}<ChevronDown :size="16" class="ui-disclosure-summary__chevron" /></summary>
            <p>{{ t.shareHint }}</p>
            <label class="field">
              <span>{{ t.peerName }}</span>
              <input :value="shown(peer).name" maxlength="40" autocomplete="off" @input="edit(peer, { name: ($event.target as HTMLInputElement).value })" />
            </label>
            <div class="row">
              <label class="check"><input type="checkbox" class="ui-check" :checked="shown(peer).share_sms" @change="edit(peer, { share_sms: ($event.target as HTMLInputElement).checked })" /><span>{{ t.shareSMS }}</span></label>
              <label class="check"><input type="checkbox" class="ui-check" :checked="shown(peer).share_calls" @change="edit(peer, { share_calls: ($event.target as HTMLInputElement).checked })" /><span>{{ t.shareCalls }}</span></label>
            </div>
            <fieldset>
              <legend>{{ t.lines }}</legend>
              <p v-if="!lines.length">{{ t.noLines }}</p>
              <label v-for="line in lines" :key="line.id" class="check">
                <input type="checkbox" class="ui-check" :checked="shown(peer).line_ids.includes(line.id)" @change="pick(peer, line.id, ($event.target as HTMLInputElement).checked)" />
                <span>{{ line.label }}</span>
              </label>
            </fieldset>
            <div class="row">
              <button type="button" class="primary-button" :disabled="!!busy || !drafts[peer.id]" @click="savePeer(peer)">{{ t.save }}</button>
              <button type="button" class="secondary-button" :disabled="!!busy" @click="remove(peer)">{{ t.remove }}</button>
              <small v-if="saved === peer.id" role="status" class="good">{{ t.saved }}</small>
            </div>
          </details>
        </article>
      </section>
    </template>

    <section v-if="status && (messages.length || status.peers.length)">
      <header class="inbox">
        <h3>{{ t.inbox }}</h3>
        <span v-if="unread" class="state on">{{ fill(t.unread, { count: unread }) }}</span>
      </header>
      <p v-if="!messages.length">{{ t.inboxNone }}</p>
      <template v-else>
        <div class="row">
          <button type="button" class="secondary-button" :disabled="!!busy || !unread" @click="changeInbox(readDirectMessages)">{{ t.markRead }}</button>
          <button type="button" class="secondary-button" :disabled="!!busy" @click="clear">{{ t.clear }}</button>
        </div>
        <article v-for="message in messages" :key="message.peer_id + message.message_id" :class="{ unread: !message.read }">
          <header>
            <div>
              <strong>{{ message.sender || t.unknown }}</strong>
              <small>{{ [message.peer_name, message.line, time(message.occurred_at)].filter(Boolean).join(' · ') }}</small>
            </div>
            <button type="button" class="icon-button" :aria-label="t.deleteOne" :title="t.deleteOne" :disabled="!!busy" @click="changeInbox(() => deleteDirectMessages(message))"><Trash2 :size="16" /></button>
          </header>
          <p class="body">{{ message.kind === 'missed_call' ? t.missed : message.body }}</p>
        </article>
      </template>
    </section>
  </div>
</template>

<style scoped>
.route-sample{display:flex;align-items:center;gap:.5rem 1rem;flex-wrap:wrap;padding:.75rem;margin-block:.6rem;border-radius:var(--radius-control);background:var(--surface);border:1px solid var(--border);font-size:.88rem}
.route-sample small{color:var(--muted)}
.direct, section, form, article { display: grid; grid-template-columns: minmax(0, 1fr); gap: 14px; }
section {
  padding: clamp(14px, 2vw, 24px);
  border: 1px solid var(--border);
  border-radius: 14px;
  background: var(--surface);
}
article { gap: 8px; padding-top: 14px; border-top: 1px solid var(--border); }
article.unread strong { color: var(--accent-strong); }
header { display: flex; gap: 12px; align-items: flex-start; }
header > div { flex: 1; min-width: 0; overflow-wrap: anywhere; }
header > svg { flex: none; color: var(--accent-strong); margin-top: 2px; }
.inbox { justify-content: space-between; align-items: center; }
h2, h3 { margin: 0; line-height: 1.45; }
h2 { font-size: 1.05rem; }
h3 { color: var(--text); font-size: .95rem; letter-spacing: normal; text-transform: none; }
summary { display: flex; gap: 6px; align-items: center; min-height: 32px; font-size: .88rem; cursor: pointer; }
p, small, li, legend { margin: 0; color: var(--muted); font-size: .84rem; line-height: 1.65; }
small { display: block; }
strong { display: block; font-size: .92rem; font-weight: 600; }
.body { color: var(--text); white-space: pre-wrap; overflow-wrap: anywhere; }
.state {
  flex: none;
  padding: 3px 10px;
  border: 1px solid var(--border);
  border-radius: 99px;
  color: var(--muted);
  font-size: .78rem;
  white-space: nowrap;
}
.state.on { color: var(--success); border-color: currentColor; }
.check { display: flex; gap: 10px; align-items: flex-start; min-height: 32px; cursor: pointer; font-size: .88rem; }
.check input { flex: none; margin-top: 3px; }
.check span { min-width: 0; overflow-wrap: anywhere; }
.fields { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 220px), 1fr)); gap: 14px; }
.row { display: flex; flex-wrap: wrap; gap: 10px 16px; align-items: center; }
.code-input { flex: 1 1 200px; min-width: 0; }
.row button { display: inline-flex; align-items: center; gap: 7px; }
details > * + * { margin-top: 12px; }
fieldset { min-width: 0; margin: 0; padding: 10px 14px; border: 1px solid var(--border); border-radius: 10px; }
.code { display: grid; justify-items: start; gap: 8px; }
.code output { font: 600 clamp(1.05rem, 5vw, 1.6rem)/1.3 var(--font-mono, ui-monospace, monospace); letter-spacing: .06em; user-select: all; }
.facts { display: flex; flex-wrap: wrap; gap: 6px; margin: 0; padding: 0; list-style: none; }
.facts li { padding: 2px 10px; border: 1px solid var(--border); border-radius: 99px; }
.notice { color: var(--warning); }
.good { color: var(--success); }
</style>
