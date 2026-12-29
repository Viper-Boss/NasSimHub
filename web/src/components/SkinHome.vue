<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import FollowupEntry from './followups/FollowupEntry.vue'
import { useI18n } from 'vue-i18n'
import {
  ArrowUpRight, CardSim, ChevronRight, MessageSquareText, PhoneCall, PhoneMissed, Phone, Send
} from '@lucide/vue'
import type { CallRecord, LineSummary, MessageThread } from '../api/types'
import type { CommunicationActivity } from '../composables/useCommunicationActivity'
import type { Skin } from '../state/appearance'
import type { moduleRows } from '../state/moduleContacts'
import { fill, skinCopy } from '../i18n/skinCopy'
import { imsText } from '../i18n/fleetVitals'
import { selectLine } from '../state/lineSelection'
import { homeGroups, hubLayout } from '../state/hubLayout'
import { contactForNumber, displayPhoneNumber, lineKey, messageResources, threadIsUnread } from '../state/workspace'
import { sessionState } from '../state/session'
import { formatRelativeDate } from '../utils/format'
import { accessTechnologyLabel } from '../utils/phoneRegion'
import { lineDisplayAlias, lineDisplayCarrier, lineDisplayNumber } from '../utils/lineIdentity'
import { collectCodeSuggestions } from '../utils/smsInsight'
import GatewayOverview from './GatewayOverview.vue'
import OrbitalEarth from './OrbitalEarth.vue'
import SignalBars from './SignalBars.vue'
import SmsCodeButton from './SmsCodeButton.vue'

type LineCard = {
  recent?: string; voice?: string
  line: LineSummary; number: string; ip: string; usb: boolean; label: string
  registered: boolean; strength: string | null; vitals?: ReturnType<typeof moduleRows>[number]['vitals']; alert: string
}
const props = defineProps<{
  skin: Skin
  lines: LineCard[]
  activities: CommunicationActivity[]
  threads: MessageThread[]
  figures: {
    unread: number | null; missed: number | null; online: number | null; present: number
    callReady: number | null; messageReady: number | null; month: string; today: string
  }
  errors: string[]
  loading: boolean
  lineNotice: string
  messageUnavailable: string
  dialUnavailable: string
}>()
const emit = defineEmits<{
  select: [activity: CommunicationActivity]
  compose: []
  call: [number: string, name: string, line: string]
}>()

const { t, locale } = useI18n()
const copy = computed(() => skinCopy(String(locale.value)))
const admin = computed(() => sessionState.role === 'admin')

// --- Lines -----------------------------------------------------------------
const cards = computed(() => props.lines.map((card, index) => {
  const line = { ...card.line, phone_number: card.number }
  return {
    ...card,
    id: lineKey(card.line),
    tone: `is-tone-${index % 6}`,
    carrier: lineDisplayCarrier(line) || lineDisplayAlias(line) || copy.value.lines,
    alias: lineDisplayCarrier(line) ? lineDisplayAlias(line) : '',
    title: lineDisplayNumber(line) || t('calls.unknownNumber'),
    technology: card.registered ? accessTechnologyLabel(card.line.serving_radio?.access_technology) : '',
    remote: card.line.iccid.startsWith('rsh:'),
    to: { path: '/devices', query: card.line.id && !card.line.module_only ? { device: card.line.id } : {} }
  }
}))
const tones = computed(() => new Map(cards.value.map(card => [card.id, card.tone])))
const online = computed(() => cards.value.filter(card => card.registered).length)
const headline = computed(() => {
  const total = cards.value.length
  if (!total) return props.lineNotice
  if (!online.value) return copy.value.noLine
  return fill(online.value === total ? copy.value.allOnline : copy.value.someOnline, { count: online.value, total })
})

// Pressing a card narrows this page to it; pressing it again shows every line.
const chosen = ref('')
const filter = computed(() => (props.skin === 'cards' && cards.value.some(card => card.id === chosen.value) ? chosen.value : ''))
function choose(card: (typeof cards.value)[number]): void {
  chosen.value = filter.value === card.id ? '' : card.id
  // Only a line that is up becomes the line calls and messages start from.
  if (chosen.value && card.registered) selectLine(card.id)
}

// --- Messages, calls and codes ---------------------------------------------
const feed = computed(() => props.activities.filter(activity =>
  props.skin === 'signal' || (activity.kind === 'message' && (!filter.value || activity.thread.line_id === filter.value))
).slice(0, props.skin === 'signal' ? 6 : 4))

const codes = computed(() => collectCodeSuggestions(props.threads, messageResources, filter.value, 3))
// A code from last week is not news, so the big display only takes today's.
const now = ref(Date.now())
const clock = setInterval(() => { now.value = Date.now() }, 30_000)
onUnmounted(() => clearInterval(clock))
const freshCodes = computed(() => codes.value.filter(item => {
  const age = now.value - Date.parse(item.timestamp)
  return age >= -30_000 && age < 86_400_000
}))
const shownKey = ref('')
watch(() => props.skin, () => { chosen.value = ''; shownKey.value = '' })
const shown = computed(() => freshCodes.value.find(item => item.key === shownKey.value) ?? freshCodes.value[0])

const nameOf = (activity: CommunicationActivity) => activity.kind === 'call'
  ? callName(activity.call)
  : activity.thread.contact_name || contactForNumber(activity.thread.peer)?.display_name ||
    displayPhoneNumber(activity.thread.peer, activity.thread.line_id)
function callName(call: CallRecord): string {
  return call.display_name || contactForNumber(call.remote_number)?.display_name ||
    displayPhoneNumber(call.remote_number, call.line_id)
}
const isUnread = (activity: CommunicationActivity) => activity.kind === 'message'
  ? threadIsUnread(activity.thread) : activity.call.missed && !activity.call.read
const lineLabel = (id: string) => cards.value.find(card => card.id === id)?.label || ''
function act(activity: CommunicationActivity): void {
  if (activity.kind === 'call' && !props.dialUnavailable) {
    emit('call', activity.call.remote_number, callName(activity.call), activity.call.line_id)
  } else emit('select', activity)
}

// --- Layout ----------------------------------------------------------------
// The page honours the owner's own order, visibility and width settings
// (Control centre -> My dashboard). Until they change them, each skin uses the
// order it was drawn in.
type Block = 'codes' | 'messages' | 'lines' | 'stats' | 'metrics'
const drawn = { cards: ['details', 'stats', 'metrics'], night: ['stats', 'details', 'metrics'], signal: ['details', 'metrics', 'stats'], classic: homeGroups } as const
const groups = computed(() => {
  const untouched = hubLayout.tiles.every((tile, index) => tile.id === homeGroups[index])
  const order: readonly string[] = untouched ? drawn[props.skin] : hubLayout.tiles.map(tile => tile.id)
  return order.map(id => hubLayout.tiles.find(tile => tile.id === id)!).filter(tile => tile?.visible)
})
const communication = computed(() => groups.value.some(tile => tile.id === 'details'))
const columns = computed(() => {
  const result: Record<'top' | 'main' | 'side' | 'wide', Block[]> = { top: [], main: [], side: [], wide: [] }
  for (const { id, expanded } of groups.value) {
    if (id === 'details') {
      if (props.skin === 'cards') result.main.push('codes')
      result[expanded ? 'wide' : 'main'].push('messages')
      if (props.skin !== 'cards') result.side.push('lines')
    } else if (expanded) result.wide.push(id)
    else result[props.skin === 'night' && id === 'stats' ? 'top' : 'side'].push(id)
  }
  return (['top', 'main', 'side', 'wide'] as const).map(id => ({ id, blocks: result[id] })).filter(column => column.blocks.length)
})
const count = (value: number | null) => value ?? '—'
</script>

<template>
  <div class="skin-home" :class="'skin-home--' + skin">
    <header class="skin-hero">
      <template v-if="skin === 'night'">
        <OrbitalEarth class="skin-hero__globe" :active="admin" />
        <h1>{{ headline }}</h1>
        <p v-if="figures.messageReady != null">{{ fill(copy.ready, { message: figures.messageReady, call: count(figures.callReady) }) }}</p>
        <div v-if="communication && shown" class="skin-codebar">
          <span>{{ shown.source }}<br><small>{{ formatRelativeDate(shown.timestamp) }}</small></span>
          <code>{{ shown.code }}</code>
          <SmsCodeButton :key="shown.key" :code="shown.code" />
        </div>
      </template>
      <template v-else-if="skin === 'signal'">
        <div class="skin-hero__lead">
          <template v-if="communication && shown">
            <h1>{{ fill(copy.codeFrom, { source: shown.source }) }}<small>{{ formatRelativeDate(shown.timestamp) }}</small></h1>
            <code class="skin-hero__digits" :style="{ '--length': Math.max(6, shown.code.length) }" aria-live="polite">{{ shown.code }}</code>
          </template>
          <template v-else>
            <p class="skin-hero__note">{{ headline }}</p>
            <h1 class="skin-hero__words">{{ figures.unread == null ? t('dashboard.unreadMessages') + ' —' : figures.unread ? fill(copy.unread, { count: figures.unread }) : copy.allRead }}</h1>
          </template>
        </div>
      </template>
      <h1 v-else>{{ t('dashboard.overview') }}</h1>
      <div class="skin-hero__actions">
        <FollowupEntry />
        <SmsCodeButton v-if="skin === 'signal' && communication && shown" :key="shown.key" :code="shown.code" />
        <RouterLink class="secondary-button" :to="{ name: 'dashboard', query: { item: 'activity' } }">{{ t('dashboard.activity') }}</RouterLink>
        <button type="button" class="primary-button" :disabled="Boolean(messageUnavailable)"
          :title="messageUnavailable || t('dashboard.newMessage')" @click="emit('compose')">
          <MessageSquareText :size="17" />{{ t('dashboard.newMessage') }}
        </button>
      </div>
      <div v-if="skin === 'signal' && communication && freshCodes.length > 1" class="skin-hero__more">
        <button v-for="item in freshCodes" :key="item.key" type="button" :aria-pressed="item.key === shown?.key" @click="shownKey = item.key">
          <span>{{ item.source }}</span><code>{{ item.code }}</code>
        </button>
      </div>
    </header>

    <div class="skin-body">
      <p v-if="errors.length" role="status" class="field-error">{{ errors.join(' · ') }}</p>
      <section v-if="skin === 'cards' && communication" class="skin-sims" :class="{ 'is-many': cards.length > 3 }" :aria-label="copy.lines">
        <article v-for="card in cards" :key="card.id || card.label" class="skin-sim" :class="[card.tone, { 'is-chosen': filter === card.id, 'is-off': !card.registered }]">
          <button type="button" class="skin-sim__face" :disabled="!card.id" :aria-pressed="Boolean(card.id) && filter === card.id" :title="card.label" @click="choose(card)">
            <span class="skin-sim__carrier"><strong>{{ card.carrier }}</strong><span v-if="card.alias">{{ card.alias }}</span></span>
            <span class="skin-sim__number"><b>{{ card.title }}</b><i class="skin-sim__chip" aria-hidden="true" /></span>
            <span class="skin-sim__facts">
              <span><SignalBars :value="card.registered ? card.line.signal_quality : null" />{{ card.technology }} <bdi dir="ltr">{{ card.strength ?? t('signal.unknown') }}</bdi></span>
              <span v-if="admin && (card.ip || card.remote)">{{ card.usb ? 'USB' : 'IP' }} <bdi dir="ltr">{{ card.ip || '—' }}</bdi></span>
              <span v-if="card.vitals?.active">IMS {{ imsText(card.vitals.ims, locale) }}</span>
              <span v-else>{{ card.voice }}</span>
              <span>{{ card.recent }}</span>
              <span v-if="card.vitals?.temperature != null">{{ card.vitals.temperature.toFixed(1) }} °C</span>
            </span>
            <span v-if="card.alert" class="skin-sim__alert">{{ card.alert }}</span>
          </button>
          <RouterLink class="skin-sim__manage" :to="card.to" :title="copy.manage" :aria-label="copy.manage + ' · ' + card.label"><ArrowUpRight :size="18" /></RouterLink>
        </article>
        <p v-if="!cards.length" class="skin-empty"><CardSim :size="28" />{{ lineNotice }}</p>
      </section>

      <div class="skin-columns">
        <div v-for="column in columns" :key="column.id" class="skin-column" :class="'is-' + column.id">
          <template v-for="block in column.blocks" :key="block">
            <section v-if="block === 'codes'" class="skin-block skin-codes">
              <header><h2>{{ copy.codes }}</h2>
                <button v-if="filter" type="button" class="text-button" @click="chosen = ''">{{ copy.showAll }}</button></header>
              <div v-if="codes.length" class="skin-codes__list">
                <SmsCodeButton v-for="item in codes" :key="item.key" :code="item.code" :source="item.source" :when="formatRelativeDate(item.timestamp)" />
              </div>
              <p v-else class="skin-codes__none">{{ copy.noCodes }}</p>
            </section>

            <section v-else-if="block === 'messages'" class="skin-block skin-feed">
              <header>
                <h2>{{ skin === 'signal' ? copy.recent : copy.messages }}</h2>
                <RouterLink :to="skin === 'signal' ? '/?item=activity' : '/messages'">{{ skin === 'signal' ? t('dashboard.activity') : t('shell.messages') }}<ChevronRight :size="16" /></RouterLink>
              </header>
              <p v-if="!feed.length" class="skin-empty">{{ loading ? t('dashboard.loadingActivities') : t('dashboard.noActivities') }}</p>
              <div v-for="activity in feed" :key="activity.key" class="skin-item"
                :class="[{ 'is-unread': isUnread(activity), 'is-missed': activity.kind === 'call' && activity.call.missed },
                  tones.get(activity.kind === 'call' ? activity.call.line_id : activity.thread.line_id)]">
                <button type="button" class="skin-item__open" @click="emit('select', activity)">
                  <span class="skin-item__mark" aria-hidden="true">
                    <template v-if="skin === 'signal'">
                      <PhoneMissed v-if="activity.kind === 'call' && activity.call.missed" :size="22" />
                      <Phone v-else-if="activity.kind === 'call'" :size="22" /><MessageSquareText v-else :size="22" />
                    </template>
                  </span>
                  <span class="skin-item__text">
                    <strong>{{ activity.kind === 'call' && activity.call.missed ? fill(copy.missed, { name: nameOf(activity) }) : nameOf(activity) }}</strong>
                    <small>{{ activity.kind === 'call' ? lineLabel(activity.call.line_id) : activity.thread.last_content }}</small>
                  </span>
                  <time :datetime="activity.timestamp">{{ formatRelativeDate(activity.timestamp) }}</time>
                </button>
                <button v-if="skin === 'signal'" type="button" class="skin-item__action" @click="act(activity)">
                  {{ activity.kind === 'message' ? copy.reply : dialUnavailable ? copy.open : copy.call }}
                </button>
              </div>
              <footer><RouterLink to="/communication/forwarding"><Send :size="15" />{{ t('homesim.forwarder.title') }}<ChevronRight :size="15" /></RouterLink></footer>
            </section>

            <section v-else-if="block === 'lines'" class="skin-block skin-lines">
              <header><h2>{{ skin === 'signal' ? headline : copy.lines }}</h2>
                <RouterLink to="/devices">{{ t('dashboard.manageDevices') }}<ChevronRight :size="16" /></RouterLink></header>
              <RouterLink v-for="card in cards" :key="card.id || card.label" class="skin-line" :class="{ 'is-off': !card.registered }" :to="card.to">
                <SignalBars :value="card.registered ? card.line.signal_quality : null" />
                <span class="skin-line__name"><strong>{{ card.carrier }}<em v-if="card.alias">{{ card.alias }}</em></strong><b>{{ card.title }}</b>
                  <small>
                    <span v-if="admin && (card.ip || card.remote)">{{ card.usb ? 'USB' : 'IP' }} <bdi dir="ltr">{{ card.ip || '—' }}</bdi></span>
                    <span v-if="card.vitals?.active">IMS {{ imsText(card.vitals.ims, locale) }}</span>
                    <span v-else>{{ card.voice }}</span>
                    <span>{{ card.recent }}</span>
                    <span v-if="card.vitals?.temperature != null">{{ card.vitals.temperature.toFixed(1) }} °C</span>
                    <span v-if="card.alert" class="skin-line__alert">{{ card.alert }}</span>
                  </small></span>
                <span class="skin-line__signal">{{ card.technology }} <bdi dir="ltr">{{ card.strength ?? t('signal.unknown') }}</bdi></span>
              </RouterLink>
              <p v-if="!cards.length" class="skin-empty">{{ lineNotice }}</p>
            </section>

            <nav v-else-if="block === 'stats'" class="skin-block skin-stats" :aria-label="t('workspaceRedesign.devicesAndServices')">
              <RouterLink v-if="skin === 'cards' && figures.missed" class="skin-stats__missed" to="/calls?filter=missed">
                <PhoneCall :size="24" /><span>{{ t('dashboard.missedCalls') }}</span><b>{{ figures.missed }}</b>
              </RouterLink>
              <RouterLink to="/messages?filter=unread"><span>{{ t('dashboard.unreadMessages') }}</span><b>{{ count(figures.unread) }}</b></RouterLink>
              <RouterLink v-if="skin !== 'cards' || !figures.missed" to="/calls?filter=missed"><span>{{ t('dashboard.missedCalls') }}</span><b>{{ count(figures.missed) }}</b></RouterLink>
              <RouterLink to="/devices"><span>{{ t('dashboard.onlineModules') }}</span><b>{{ count(figures.online) }}<small v-if="figures.online != null"> / {{ figures.present }}</small></b></RouterLink>
              <RouterLink to="/traffic"><span>{{ t('dashboard.monthTraffic') }}</span><b>{{ figures.month }}</b></RouterLink>
              <RouterLink to="/traffic"><span>{{ t('traffic.todayTraffic') }}</span><b>{{ figures.today }}</b></RouterLink>
            </nav>
            <GatewayOverview v-else />
          </template>
        </div>
      </div>
    </div>
  </div>
</template>
