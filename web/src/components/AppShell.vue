<script setup lang="ts">
import { sipText } from '../i18n/sipMessages'
import { useHandheld } from '../composables/useHandheld'
import { directTitle } from '../i18n/directEntry'
import { useFleetAlerts } from '../state/fleetAlerts'
import {fleetWord} from '../i18n/fleetHealth'
import { hubLayout,loadHubLayout,setPrivacy } from '../state/hubLayout'
import { Cable, EyeOff } from '@lucide/vue'
import { centerLabel,privateText } from '../i18n/hubEntry'
import { listenForHiddenCommands } from '../state/hiddenCommands'
import { computed, provide, defineAsyncComponent, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterView, useRoute, useRouter } from 'vue-router'
import {
  PanelsTopLeft,
  AudioLines,
  Send,
  Bluetooth,
  KeyRound,
  Wifi,
  RadioTower,
  Network,
  Waypoints,
  Globe,
  Shield,
  Smartphone,
  Link2,
  Server,
  Activity,
  ArrowLeft,
  BellOff,
  BellRing,
  ChartNoAxesCombined,
  Cpu,
  House,
  Menu,
  MessageSquareText,
  Phone,
  PhoneCall,
  Settings,
  TestTube2,
  UsersRound,
  X,
  MessageCircleHeart
} from '@lucide/vue'
import { communicationParent, communicationParents, deviceSections, networkSections, routeSection, workspacePath, settingsParentRoute, visibleSettingsSectionIDs } from './settings/settingsNavigation'
import { nknUnlockState } from '../state/nknUnlock'
import { dhtUnlockState } from '../state/dhtUnlock'
import { advancedNetworkVisible } from '../state/advancedNetwork'
import { fixtureMode } from '../api/client'
import {
  callState,
  initializeCallRuntime,
  isLiveCallSession,
  occupiedLineIDs,
  shutdownCallRuntime
} from '../state/call'
import {
  initializeBrowserAudio,
  shutdownAudioDevices
} from '../state/audio'
import {
  browserNotificationState,
  initializeBrowserNotifications,
  shutdownBrowserNotifications,
  resumeWebPush,
  toggleBrowserNotifications
} from '../state/browserNotifications'
import {
  initializeBrowserSounds,
  shutdownBrowserSounds
} from '../state/browserSounds'
import {
  initializeMessageRuntime,
  shutdownMessageRuntime
} from '../state/messageRuntime'
import { initializeForegroundCommunicationRefresh } from '../state/foregroundCommunication'
import {
  initializeRuntimeEvents,
  shutdownRuntimeEvents
} from '../state/runtimeEvents'
import { sessionState } from '../state/session'
import {
  initializeApplicationVersionChecks
} from '../state/staleAssetRecovery'
import { openDialer, showCallSurface, uiState } from '../state/ui'
import {
  bootstrapResource,
  contactsResource,
  threadsResource,
  callsResource,
  loadBootstrap,
  loadContacts
} from '../state/workspace'
import AudioSettingsMenu from './AudioSettingsMenu.vue'
import BaseAvatar from './BaseAvatar.vue'
import AppearanceToggle from './AppearanceToggle.vue'
import DialerPanel from './DialerPanel.vue'
import GlobalSearch from './GlobalSearch.vue'
import IncomingCallModeControl from './IncomingCallModeControl.vue'
import LineStatusStrip from './LineStatusStrip.vue'
import OverlayDialog from './OverlayDialog.vue'
import PopoverTransition from './PopoverTransition.vue'
// Loaded on demand, not with the shell. The card only exists while the
// popover is open, and it drags in the device-configuration store (for the
// module restart) and its own gauge CSS -- which is 0.9 KiB of the startup
// budget, measured, for a panel most visits never open.
const RuntimeStatusCard = defineAsyncComponent(() => import('./RuntimeStatusCard.vue'))
// Loaded after the shell: it only draws something while an update is on its way.
const UpdateButton = defineAsyncComponent(() => import('./UpdateButton.vue'))
const ReminderPulse = defineAsyncComponent(() => import('./followups/ReminderPulse.vue'))
import { profileAvatarState } from '../state/profileAvatar'

import type { NKNNetworkStatus } from '../api/client'
provide('hubNetwork', ref<NKNNetworkStatus | null>(null))

const route = useRoute()
const router = useRouter()
const { t, locale } = useI18n()
const fleetWarning=useFleetAlerts(locale,()=>{void router.push('/devices/node-pairing')})
const permanentDialer = ref(false)
const nonModalDialer = ref(false)
const mobileMoreOpen = ref(false)
const occupiedLineCount = computed(() => occupiedLineIDs().size)
const profileContact = computed(() =>
  contactsResource.data.find(contact => contact.id === sessionState.profileContactID)
)
// Rail avatar: user-uploaded avatar wins, then the profile contact's photo.
const railAvatar = computed(
  () => profileAvatarState.avatar || profileContact?.value?.avatar || ''
)
// The runtime popover RENDERS OUTSIDE THE RAIL, as a fixed-position sibling of
// it, and is positioned from the avatar's own rectangle.
//
// The rail scrolls -- `.app-shell .rail { overflow-y: auto }` -- and a box with
// overflow in one axis clips the other as well, so a positioned child of the
// rail is cropped to the rail's width. The rail is about 90px wide and this
// card is 340px, which is the "card is covered" the operator reported: three
// quarters of it was outside the crop.
const runtimeCardOpen = ref(false)
const runtimeCardRoot = ref<HTMLElement | null>(null)
const runtimeCardPop = ref<HTMLElement | null>(null)
const runtimeCardPosition = ref({ top: 0, left: 0 })

/**
 * Place the card beside the avatar, then pull it back inside the viewport.
 *
 * Beside rather than below, because the rail is a narrow column at the left
 * edge and a 340px card hung under a 90px button would sit mostly off-screen
 * at the bottom of a short window.
 *
 * The card's size is MEASURED, not declared here: its width and height are set
 * by its own stylesheet and its own content, and a copy of either number in
 * this file is a second source of truth that goes stale the first time the card
 * changes. On the opening pass it has not rendered yet, so the fallbacks stand
 * in and the caller re-runs this on the next tick with the real box.
 */
function placeRuntimeCard(): void {
  const anchor = runtimeCardRoot.value?.getBoundingClientRect()
  if (!anchor) return
  const card = runtimeCardPop.value?.getBoundingClientRect()
  const width = card?.width || 340
  const height = card?.height || 0
  runtimeCardPosition.value = {
    left: Math.max(12, Math.min(anchor.right + 10, window.innerWidth - width - 12)),
    top: Math.max(12, Math.min(anchor.top, window.innerHeight - height - 12))
  }
}

function toggleRuntimeCard(): void {
  runtimeCardOpen.value = !runtimeCardOpen.value
  if (!runtimeCardOpen.value) return
  placeRuntimeCard()
  // Again once the card exists and its height can be measured.
  void nextTick(() => placeRuntimeCard())
}

function handleRuntimeClickOutside(event: MouseEvent): void {
  if (!runtimeCardOpen.value) return
  const target = event.target as Node
  // Both halves have to be checked now that the card is not a descendant of
  // the button's wrapper: without the second test, a click anywhere inside the
  // teleported card -- including on its own buttons -- closed it.
  if (runtimeCardRoot.value?.contains(target)) return
  if (runtimeCardPop.value?.contains(target)) return
  runtimeCardOpen.value = false
}

function onRuntimeViewportChange(): void {
  if (runtimeCardOpen.value) placeRuntimeCard()
}

function onRuntimeKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape') runtimeCardOpen.value = false
}
const activeCallPresent = computed(() =>
  callState.sessions.some(isLiveCallSession)
)
const incomingCallRinging = computed(
  () =>
    !callState.owned &&
    callState.sessions.some(
      session =>
        session.direction === 'incoming' &&
        session.phase === 'ringing' &&
        session.control_state === 'available'
    )
)
const minimizedIncomingCall = computed(
  () => incomingCallRinging.value && uiState.callMinimized
)
const minimizedActiveCall = computed(
  () =>
    callState.sessions.some(
      session => session.control_state === 'owned' && session.phase === 'active'
    ) && uiState.callMinimized
)
const mobileCallTitle = computed(() => {
  if (incomingCallRinging.value) return t('shell.openIncomingCall')
  if (activeCallPresent.value) return t('shell.returnToCall')
  return t('shell.openDialer')
})
const browserNotificationTitle = computed(() => {
  if (!browserNotificationState.secureContext) return t('shell.notificationsRequireHTTPS')
  if (!browserNotificationState.supported) return t('shell.notificationsUnsupported')
  if (browserNotificationState.requesting) return t('shell.notificationsRequesting')
  if (browserNotificationState.preferenceEnabled) return t('shell.notificationsDisable')
  if (browserNotificationState.permission === 'denied') {
    return t('shell.notificationsDenied')
  }
  if (browserNotificationState.error) return browserNotificationState.error
  return t('shell.notificationsEnable')
})

function openMobileCall(): void {
  if (activeCallPresent.value) showCallSurface()
  else openDialer()
}
let dialerMediaQuery: MediaQueryList | undefined
let nonModalDialerMediaQuery: MediaQueryList | undefined
let mountGeneration = 0
let stopApplicationVersionChecks: (() => void) | undefined
let stopForegroundCommunicationRefresh: (() => void) | undefined
const communicationNav = computed(() => [
  { name: 'messages', label: t('shell.messages'), icon: MessageSquareText, to: { name: 'messages', params: { threadRef: '' } } },
  { name: 'calls', label: t('shell.calls'), icon: Phone, to: { name: 'calls' } },
  { name: 'recordings', label: t('shell.recordings'), icon: AudioLines, to: { name: 'recordings' } },
  { name: 'contacts', label: t('shell.contacts'), icon: UsersRound, to: { name: 'contacts', params: { contactId: '' } } },
  ...(sessionState.role === 'admin'
    ? [{ name: 'nmobile', label: t('homesim.nmobile.title'), icon: MessageCircleHeart, to: { name: 'nmobile' } }]
    : [])
])
const unread = computed(() => threadsResource.data.reduce((n, item) => n + Math.max(item.marked_unread ? 1 : 0, item.unread_count), 0))
const missed = computed(() => callsResource.data.filter(item => item.missed && !item.read).length)
const counts = computed<Record<string, number>>(() => ({ messages: unread.value, calls: missed.value }))
const primaryNav = computed(() => [
  { name: 'dashboard', label: t('shell.home'), icon: House },
  { name: 'messages', label: t('workspaceRedesign.communication'), icon: MessageSquareText, params: { threadRef: '' } },
  { name: 'settings', label: t('settings.devices'), icon: Cpu, params: { section: 'devices' } },
  { name: 'traffic', label: t('workspaceRedesign.network'), icon: ChartNoAxesCombined }
])
const currentSection = computed(() => (route.name === 'settings' || route.name === 'device-home') ? routeSection(route) : '')
const visibleSections = computed(() => visibleSettingsSectionIDs({
  isAdmin: sessionState.role === 'admin', canPairIOS: sessionState.iosPairingEnabled,
  advancedNetwork: advancedNetworkVisible.value, nknUnlocked: nknUnlockState.unlocked, dhtUnlocked: dhtUnlockState.unlocked
}))
const communicationPage = computed(() => communicationParent(currentSection.value, route.query.from) || route.name)
const inCommunication = computed(() => communicationNav.value.some(item => item.name === communicationPage.value))
const inDevices = computed(() => deviceSections.some(id => id === currentSection.value && visibleSections.value.includes(id)))
const inNetwork = computed(() => route.name === 'traffic' || networkSections.some(id => id === currentSection.value && visibleSections.value.includes(id)))
const inSettings = computed(() => route.name === 'settings' && !inDevices.value && !inNetwork.value && !inCommunication.value)
const sectionIcons: Record<string, typeof Cpu> = {
  devices: Cpu, f50: Wifi, pairing: KeyRound, airsim: Smartphone, sip: Smartphone, 'node-pairing': RadioTower,
  'rustsimhub-bluetooth': Bluetooth, diagnostics: Activity, 'net-switches': Waypoints,
  connectivity: Link2, wireguard: Shield, 'nkn-node': Server, 'nkn-network': Globe, dht: Network, direct: Cable
}
const sectionNav = computed(() => {
  if (inCommunication.value) {
    const page = communicationPage.value
    const tools = (Object.keys(communicationParents) as (keyof typeof communicationParents)[])
      .filter(id => visibleSections.value.includes(id) && communicationParent(id, page) === page)
      .map(id => ({
        name: 'tool-' + id, label: sectionLabels.value[id], icon: id === 'forwarding' ? BellRing : Settings,
        to: { path: workspacePath(id)!, query: page === 'recordings' ? { from: 'recordings' } : {} }
      }))
    return [...communicationNav.value, ...tools]
  }
  const sections = inDevices.value ? deviceSections : inNetwork.value ? networkSections : []
  const tabs = sections.filter(id => visibleSections.value.includes(id)).map(id => ({
    name: id, label: id === 'devices' ? t('workspaceRedesign.localDevices') : sectionLabels.value[id],
    icon: sectionIcons[id] ?? Cpu, to: { path: workspacePath(id)! }
  }))
  if (inNetwork.value) return [
    { name: 'traffic', label: t('shell.traffic'), icon: ChartNoAxesCombined, to: { name: 'traffic' } }, ...tabs
  ]
  return tabs
})
watch(()=>sessionState.userID,id=>loadHubLayout(id),{immediate:true})
const privateCopy=computed(()=>privateText(locale.value))
function privacyKey(e: KeyboardEvent){
  if(e.ctrlKey&&e.shiftKey&&e.code==='KeyL'){e.preventDefault();setPrivacy(!hubLayout.privacy)}
}
onMounted(()=>window.addEventListener('keydown',privacyKey))
onBeforeUnmount(()=>{ window.removeEventListener('keydown',privacyKey);setPrivacy(false) })
const centerName = computed(() => String(locale.value).startsWith('zh') ? centerLabel : 'Control center')
const mobileSecondaryNav = computed(() => [
  { name: 'center', label: centerName.value, icon: PanelsTopLeft, to: { name: 'center' } },
  { name: 'settings', label: t('shell.settings'), icon: Settings, to: { name: 'settings', params: { section: '' } } },
])
const sectionLabels = computed<Record<string, string>>(() => ({
    preferences: t('settings.system'),
    security: t('settings.account'),
    users: t('settings.users'),
    contacts: t('settings.contactsSync'),
    audio: t('settings.audio'),
    pairing: t('settings.iosApp'),
    'node-pairing': t('homesim.navigation.nodePairing'),
    devices: t('settings.devices'),
    forwarding: t('homesim.navigation.forwarding'),
    'call-services': t('settings.callServices'),
    'call-integrations': t('homesim.navigation.callIntegrations'),
    airsim: t('settings.airsim'),
    sip: sipText(locale.value, 'SIP phones'),
    'rustsimhub-bluetooth': t('homesim.navigation.bluetooth'),
    'net-switches': t('settings.netSwitches'),
    'nkn-node': t('settings.nknNode'),
    'nkn-network': t('settings.nknNetwork'),
    wireguard: 'WireGuard',
    dht: 'DHT',
    direct: directTitle(locale.value),
    f50: t('settings.f50'),
    connectivity: t('settings.tls'),
    diagnostics: t('settings.diagnostics'),
    about: t('settings.about')
}))
const mobileSettingsSection = computed(() => sectionLabels.value[currentSection.value] || '')
const mobileOverviewFromSettings = computed(
  () => route.name === 'dashboard' && route.query.from === 'settings'
)
const mobileTrafficFromSettings = computed(
  () => route.name === 'traffic' && route.query.from === 'settings'
)
const settingsUserDetailOpen = computed(
  () =>
    route.name === 'settings' &&
    route.params.section === 'users' &&
    (typeof route.query.user === 'string' || route.query.newUser === '1')
)
const settingsDeviceDetailOpen = computed(
  () =>
    currentSection.value === 'devices' &&
    typeof route.query.device === 'string'
)
const mobileCommunicationDetailOpen = computed(() => {
  switch (route.name) {
    case 'dashboard':
      return typeof route.query.item === 'string'
    case 'contacts':
      return Boolean(route.params.contactId)
    case 'messages':
      return (
        Boolean(route.params.threadRef) ||
        Object.prototype.hasOwnProperty.call(route.query, 'compose')
      )
    case 'calls':
    case 'recordings':
      return typeof route.query.selected === 'string'
    default:
      return false
  }
})
const mobileShellBackVisible = computed(
  () =>
    (Boolean(mobileSettingsSection.value) && (!inDevices.value || currentSection.value !== 'devices' || route.query.from === 'settings' || settingsDeviceDetailOpen.value)) ||
    mobileOverviewFromSettings.value ||
    mobileTrafficFromSettings.value ||
    mobileCommunicationDetailOpen.value
)
const mobileDrilldownControlsHidden = computed(() =>
  mobileShellBackVisible.value && (!(inDevices.value || inNetwork.value || inCommunication.value) || settingsDeviceDetailOpen.value)
)
const mobileBackTitle = computed(() => {
  if (settingsUserDetailOpen.value) return t('users.backToUsers')
  if (currentSection.value) {
    const parent = settingsParentRoute(currentSection.value, route.query.from)
    const label = settingsDeviceDetailOpen.value ? t('settings.devices') :
      parent.name === 'traffic' ? t('workspaceRedesign.network') :
      communicationParent(currentSection.value, route.query.from) ? t('shell.' + parent.name) :
      sectionLabels.value[parent.params?.section || ''] || t('settings.title')
    return t('homesim.navigation.back', { page: label })
  }
  if (mobileOverviewFromSettings.value || mobileTrafficFromSettings.value) {
    return t('settings.back')
  }
  switch (route.name) {
    case 'dashboard':
      return t('dashboard.backHome')
    case 'contacts':
      return t('contacts.back')
    case 'messages':
      return t('messages.back')
    case 'calls':
      return t('calls.back')
    case 'recordings':
      return t('recordings.back')
    default:
      return t('settings.back')
  }
})
const mobilePageTitle = computed(() => {
  if (route.name === 'center') return centerName.value
  if (route.name === 'dashboard') return route.query.item ? t('dashboard.activity') : t('homesim.brand')
  if (route.name === 'settings' || route.name === 'device-home') return mobileSettingsSection.value || t('shell.settings')
  if (inCommunication.value) return communicationNav.value.find(item => item.name === route.name)?.label || t('workspaceRedesign.communication')
  return primaryNav.value.find(item => item.name === route.name)?.label || ''
})

function primaryNavItemCurrent(name: string): boolean {
  if (name === 'messages') return inCommunication.value
  if (name === 'traffic') return inNetwork.value
  if (name === 'settings') return inDevices.value
  return route.name === name
}

watch(() => route.fullPath, async () => {
  runtimeCardOpen.value = false
  await nextTick()
  document.querySelector('.route-stage > .workspace-section-nav .is-current')?.scrollIntoView({ block:'nearest', inline:'nearest' })
}, { immediate: true })

function toggleMobileMore(): void {
  if (mobileMoreOpen.value) {
    closeMobileMore()
    return
  }
  mobileMoreOpen.value = true
}

function closeMobileMore(): void {
  mobileMoreOpen.value = false
}

watch(
  () => sessionState.status,
  status => {
    if (status !== 'anonymous') return
    void router.replace({
      name: 'login',
      query: { redirect: route.fullPath }
    })
  }
)

watch(
  () => route.fullPath,
  () => {
    mobileMoreOpen.value = false
  }
)

async function bootstrap(): Promise<void> {
  await loadBootstrap(true)
}

async function initializeWorkspaceRuntime(currentGeneration: number): Promise<void> {
  await bootstrap()
  if (currentGeneration !== mountGeneration) return
  if (!fixtureMode && !import.meta.env.DEV) {
    stopApplicationVersionChecks = initializeApplicationVersionChecks(
      window,
      document
    )
  }
  initializeRuntimeEvents()
}

function syncDialerMode(): void {
  permanentDialer.value = dialerMediaQuery?.matches ?? false
  nonModalDialer.value = nonModalDialerMediaQuery?.matches ?? false
}

function handleMobileBack(): void {
  if (settingsUserDetailOpen.value) {
    void router.push({
      name: 'settings',
      params: { section: 'users' }
    })
    return
  }
  if (settingsDeviceDetailOpen.value) {
    void router.push({
      name: 'settings',
      params: { section: 'devices' }, query: route.query.from === 'settings' ? { from: 'settings' } : {}
    })
    return
  }
  if (currentSection.value) {
    void router.push(settingsParentRoute(currentSection.value, route.query.from))
    return
  }
  if (mobileOverviewFromSettings.value || mobileTrafficFromSettings.value) {
    void router.push({ name: 'settings' })
    return
  }

  const query = { ...route.query }
  switch (route.name) {
    case 'dashboard':
      if (route.query.from === 'activity') {
        void router.push({ name: 'dashboard', query: { item: 'activity' } })
        return
      }
      delete query.item
      void router.push({ name: 'dashboard', query })
      return
    case 'contacts':
      void router.push({ name: 'contacts' })
      return
    case 'messages':
      delete query.compose
      void router.push({ name: 'messages', query })
      return
    case 'calls':
      delete query.selected
      void router.push({ name: 'calls', query })
      return
    case 'recordings':
      delete query.selected
      void router.push({ name: 'recordings', query })
      return
    default:
      void router.push({ name: 'settings' })
  }
}

useHandheld(() => mobileShellBackVisible.value ? route.fullPath : '', handleMobileBack)

onMounted(() => {
  mountGeneration += 1
  const currentGeneration = mountGeneration
  void initializeBrowserAudio()
  initializeBrowserNotifications()
  initializeBrowserSounds()
  // The hidden commands are typed, not clicked. Listening here rather than in
  // the pages they reveal means every phrase works wherever the operator
  // happens to be -- which used to be true of "wireguard" alone.
  listenForHiddenCommands()
  initializeCallRuntime(router)
  initializeMessageRuntime(router)
  stopForegroundCommunicationRefresh = initializeForegroundCommunicationRefresh()
  void resumeWebPush(router)
  void initializeWorkspaceRuntime(currentGeneration)
  void loadContacts()
  dialerMediaQuery = window.matchMedia('(min-width: 1480px)')
  nonModalDialerMediaQuery = window.matchMedia('(min-width: 861px)')
  dialerMediaQuery.addEventListener('change', syncDialerMode)
  nonModalDialerMediaQuery.addEventListener('change', syncDialerMode)
  syncDialerMode()
  document.addEventListener('click', handleRuntimeClickOutside)
  document.addEventListener('keydown', onRuntimeKeydown)
  // Re-placed on resize only. A scroll listener would be dead weight: the body
  // does not scroll, and the avatar's wrapper is `position: sticky; top: 0`
  // inside the rail, so the rail's own scrolling never moves the anchor.
  window.addEventListener('resize', onRuntimeViewportChange)
})

onBeforeUnmount(() => {
  mountGeneration += 1
  dialerMediaQuery?.removeEventListener('change', syncDialerMode)
  nonModalDialerMediaQuery?.removeEventListener('change', syncDialerMode)
  document.removeEventListener('click', handleRuntimeClickOutside)
  document.removeEventListener('keydown', onRuntimeKeydown)
  window.removeEventListener('resize', onRuntimeViewportChange)
  stopApplicationVersionChecks?.()
  stopApplicationVersionChecks = undefined
  stopForegroundCommunicationRefresh?.()
  stopForegroundCommunicationRefresh = undefined
  shutdownRuntimeEvents()
  shutdownMessageRuntime()
  shutdownCallRuntime()
  shutdownBrowserSounds()
  void import('../state/dtmfAudio').then(m => m.shutdownDTMFAudio())
  shutdownBrowserNotifications()
  shutdownAudioDevices()
})
</script>

<template>
  <div class="app-shell">
    <ReminderPulse v-if="!fixtureMode" :muted="hubLayout.privacy || activeCallPresent || uiState.dialerOpen" />
    <OverlayDialog :open="hubLayout.privacy" layer="critical" placement="center" :close-on-backdrop="false" :close-on-escape="false" :label="privateCopy[0]" surface-class="privacy-surface">
      <div class="privacy-curtain">
        <div v-if="bootstrapResource.data?.lines.length" class="safe-grid">
          <div v-for="(item,i) in bootstrapResource.data.lines" :key="i">
            <strong>{{fleetWord(locale,'line')}} {{i+1}}</strong>
            <span>{{typeof item.signal_quality==='number'&&item.signal_quality>=0&&item.signal_quality<=100?Math.round(item.signal_quality)+'%':'—'}}</span>
          </div>
        </div>
        <EyeOff :size="34"/><strong>{{ privateCopy[1] }}</strong><small>{{ privateCopy[2] }}</small>
        <button type="button" class="secondary-button" @click="setPrivacy(false)">{{ privateCopy[3] }}</button>
      </div>
    </OverlayDialog>
    <aside class="rail"  :aria-label="t('shell.primaryNavigation')">
      <div ref="runtimeCardRoot" class="brand-mark-wrap">
        <button
          class="brand-mark"
          type="button"
          :aria-expanded="runtimeCardOpen"
          :aria-label="t('runtimeStatus.title')"
          :title="t('runtimeStatus.title')"
          @click.stop="toggleRuntimeCard"
        >
          <span class="brand-mark__logo" aria-hidden="true">
            <img src="/favicon.svg" width="36" height="36" alt="" />
          </span>
          <span class="brand-mark__identity">
            <strong class="brand-mark__name">{{ t('homesim.brand') }}</strong>
            <small>NASSIMHUB</small>
          </span>
          <span class="brand-mark__avatar">
            <BaseAvatar
              :name="profileContact?.display_name || sessionState.username"
              :src="railAvatar"
              fallback="person"
              :palette-key="profileContact?.id || sessionState.userID"
            />
          </span>
        </button>
      </div>

      <nav class="rail__primary" :aria-label="t('shell.primaryNavigation')">
        <RouterLink class="rail-link" :class="{ 'is-current': route.name === 'dashboard' && !route.query.item }" to="/">
          <House :size="19" /><span>{{ t('shell.home') }}</span>
        </RouterLink>
        <RouterLink class="rail-link" :class="{ 'is-current': route.name === 'dashboard' && route.query.item }" :to="{ name: 'dashboard', query: { item: 'activity' } }">
          <Activity :size="19" /><span>{{ t('dashboard.activity') }}</span>
        </RouterLink>
        <div class="rail-category">{{ t('workspaceRedesign.communication') }}</div>
        <RouterLink v-for="item in communicationNav" :key="item.name" class="rail-link"
          :class="{ 'is-current': communicationPage === item.name && currentSection !== 'forwarding' }"
          :to="item.to" :title="item.label">
          <component :is="item.icon" :size="19" /><span>{{ item.label }}</span>
          <span v-if="counts[item.name]" class="rail-count">{{ counts[item.name]! > 99 ? '99+' : counts[item.name] }}</span>
        </RouterLink>
        <RouterLink v-if="visibleSections.includes('forwarding')" class="rail-link" :class="{ 'is-current': currentSection === 'forwarding' }" to="/communication/forwarding">
          <Send :size="19" /><span>{{ t('homesim.forwarder.title') }}</span>
        </RouterLink>
        <div class="rail-category">{{ t('workspaceRedesign.devicesAndServices') }}</div>
        <RouterLink class="rail-link" :class="{ 'is-current': route.name === 'center' }" to="/center">
          <PanelsTopLeft :size="19" /><span>{{ centerName }}</span>
        </RouterLink>
        <RouterLink class="rail-link" :class="{ 'is-current': inDevices }" to="/devices">
          <Cpu :size="19" /><span>{{ t('settings.devices') }}</span>
        </RouterLink>
        <RouterLink class="rail-link" :class="{ 'is-current': inNetwork }" to="/traffic">
          <ChartNoAxesCombined :size="19" /><span>{{ t('workspaceRedesign.network') }}</span>
        </RouterLink>
      </nav>

      <button type="button" class="rail-link hub-private-button" :title="privateCopy[0]" @click="setPrivacy(true)"><EyeOff :size="18"/><span>{{ privateCopy[0] }}</span></button>
      <nav class="rail__secondary"  :data-label="t('settings.system')">
        <RouterLink
          class="rail-link"
          :class="{ 'is-current': inSettings }"
          :to="{ name: 'settings', params: { section: '' } }"
          :title="t('shell.settings')"
        >
          <Settings :size="22" />
          <span>{{ t('shell.settings') }}</span>
        </RouterLink>
      </nav>
    </aside>

    <!-- The runtime popover, a SIBLING OF THE RAIL rather than a child of the
         avatar it belongs to. The rail scrolls, and a scroll container clips
         both axes, so a 340px card positioned inside a ~90px rail was cropped
         to a quarter of itself. Out here it is `position: fixed` against the
         viewport -- nothing between it and the viewport clips or creates a
         containing block -- and AppShell writes its coordinates from the
         avatar's own rectangle.

         Deliberately not teleported and not an OverlayDialog. Teleporting out
         to the body would work, but the app reserves that for modal surfaces,
         which all go through OverlayDialog so they share one focus trap, one
         inert background and one layer; a contract test enforces it, and it
         matches on the tag name anywhere in the file, comments included. This
         card is not a modal: there is no backdrop, the page stays live behind
         it, and a click anywhere else simply closes it. Being a sibling of the
         rail escapes the clip without either mechanism. -->
    <PopoverTransition>
      <div
        v-if="runtimeCardOpen"
        ref="runtimeCardPop"
        class="runtime-card-pop"
        :style="{ top: `${runtimeCardPosition.top}px`, left: `${runtimeCardPosition.left}px` }"
        @click.stop
      >
        <RuntimeStatusCard />
      </div>
    </PopoverTransition>

    <main class="shell-main">
      <header class="shell-header" :class="{ 'has-fixture-badge': fixtureMode }">
        <button
          v-if="mobileShellBackVisible"
          class="icon-button mobile-shell-back"
          type="button"
          :title="mobileBackTitle"
          :aria-label="mobileBackTitle"
          @click="handleMobileBack"
        >
          <ArrowLeft :size="20" />
        </button>
        <div class="mobile-brand">{{ mobilePageTitle }}</div>
        <div class="shell-header__loc">
          <div class="shell-location" aria-hidden="true">
            <span>NasSimHub</span><span>/</span><strong>{{ mobilePageTitle }}</strong>
          </div>
          <LineStatusStrip />
        </div>
        <GlobalSearch />
        <div
          v-if="fixtureMode"
          class="fixture-badge"
          :title="t('shell.fixtureDataHint')"
        >
          <TestTube2 :size="15" />
          {{ t('homesim.fixture') }}
        </div>
        <div class="shell-header__right">
          <div
            class="shell-header__controls"
            :class="{ 'is-hidden-on-mobile': mobileDrilldownControlsHidden }"
          >
            <UpdateButton v-if="sessionState.role === 'admin' && !fixtureMode" />
            <IncomingCallModeControl v-if="sessionState.role === 'admin'" />
            <button v-if="fleetWarning" type="button" class="icon-button fleet-warning" :aria-label="fleetWarning" :title="fleetWarning" @click="router.push('/devices/node-pairing')"><Activity :size="18"/></button>
            <AppearanceToggle />
            <button
              class="icon-button"
              :class="{ 'is-active': browserNotificationState.active }"
              type="button"
              :disabled="
                browserNotificationState.requesting ||
                !browserNotificationState.secureContext ||
                !browserNotificationState.supported ||
                (browserNotificationState.permission === 'denied' &&
                  !browserNotificationState.preferenceEnabled)
              "
              :title="browserNotificationTitle"
              :aria-label="browserNotificationTitle"
              :aria-pressed="browserNotificationState.active"
              @click="toggleBrowserNotifications"
            >
              <BellRing v-if="browserNotificationState.active" :size="19" />
              <BellOff v-else :size="19" />
            </button>
            <AudioSettingsMenu />
            <button
              class="icon-button shell-dialer-toggle"
              type="button"
              :title="t('shell.openDialer')"
              :aria-label="t('shell.openDialer')"
              @click="openDialer()"
            >
              <PhoneCall :size="19" />
            </button>
          </div>
          <button
            class="icon-button mobile-nav__dial"
            :class="{
              'is-current': uiState.dialerOpen || activeCallPresent,
              'is-ringing': minimizedIncomingCall,
              'is-active-call': minimizedActiveCall
            }"
            type="button"
            :title="mobileCallTitle"
            :aria-label="mobileCallTitle"
            :aria-pressed="uiState.dialerOpen || activeCallPresent"
            @click="openMobileCall"
          >
            <span class="mobile-nav__dial-icon">
              <span
                v-if="minimizedIncomingCall"
                class="mobile-nav__ring-wave mobile-nav__ring-wave--inner"
                aria-hidden="true"
              />
              <span
                v-if="minimizedIncomingCall"
                class="mobile-nav__ring-wave mobile-nav__ring-wave--outer"
                aria-hidden="true"
              />
              <PhoneCall :size="23" />
              <span
                v-if="occupiedLineCount > 0"
                class="mobile-nav__call-count"
                aria-hidden="true"
              >
                {{ occupiedLineCount }}
              </span>
            </span>
          </button>
          <button
            class="icon-button mobile-nav__more"
            :class="{ 'is-current': inSettings }"
            type="button"
            :title="t('common.more')"
            :aria-label="t('common.more')"
            aria-controls="mobile-more-menu"
            :aria-expanded="mobileMoreOpen"
            @click="toggleMobileMore"
          >
            <Menu :size="21" />
          </button>
        </div>
      </header>

      <div
        v-if="bootstrapResource.status === 'error' || bootstrapResource.status === 'forbidden'"
        class="bootstrap-alert"
        role="alert"
      >
        <span>{{ bootstrapResource.error }}</span>
        <button class="text-button" v-if="bootstrapResource.status === 'error'" type="button" @click="bootstrap">
          {{ t('common.retry') }}
        </button>
      </div>

      <div class="route-stage" :class="{ 'route-stage--devices': inDevices, 'route-stage--network': inNetwork }">
        <nav
          v-if="sectionNav.length"
          class="workspace-section-nav"
          :class="{ 'is-hidden-on-mobile': mobileDrilldownControlsHidden,
            'only-communication': inCommunication && !sectionNav.some(item => item.name.startsWith('tool-') && item.name !== 'tool-forwarding') }"
          :aria-label="inCommunication ? t('workspaceRedesign.communication') : inNetwork ? t('workspaceRedesign.network') : t('settings.devices')"
        >
          <RouterLink v-for="item in sectionNav" :key="item.name" :to="item.to" :class="{ 'communication-tab': inCommunication && (!item.name.startsWith('tool-') || item.name === 'tool-forwarding'), 'is-current': (currentSection && inCommunication ? 'tool-' + currentSection : currentSection || route.name) === item.name }">
            <component :is="item.icon" :size="17" />
            <span>{{ item.label }}</span>
          </RouterLink>
        </nav>
        <div class="workspace-route-content">
          <RouterView v-slot="{ Component }">
            <Transition name="route-view">
              <div :key="String(route.name || route.path)" class="route-view">
                <component :is="Component" />
              </div>
            </Transition>
          </RouterView>
        </div>
      </div>
    </main>

    <OverlayDialog
      :open="mobileMoreOpen"
      size="large"
      labelledby="mobile-more-title"
      initial-focus=".mobile-more-links a"
      @close="closeMobileMore"
    >
      <div id="mobile-more-menu" class="mobile-more-sheet">
          <button type="button" class="secondary-button" @click="closeMobileMore();setPrivacy(true)"><EyeOff :size="18"/>{{ privateCopy[0] }}</button>
          <header class="mobile-more-sheet__header">
            <h2 id="mobile-more-title">{{ t('common.more') }}</h2>
            <button v-if="fleetWarning" type="button" class="icon-button fleet-warning" :aria-label="fleetWarning" :title="fleetWarning" @click="router.push('/devices/node-pairing')"><Activity :size="18"/></button>
            <AppearanceToggle />
            <button type="button" class="icon-button" :title="browserNotificationTitle" :aria-label="browserNotificationTitle"
              :disabled="!browserNotificationState.secureContext || !browserNotificationState.supported || browserNotificationState.requesting || (browserNotificationState.permission === 'denied' && !browserNotificationState.preferenceEnabled)"
              @click="toggleBrowserNotifications">
              <BellRing v-if="browserNotificationState.active" :size="19" /><BellOff v-else :size="19" />
            </button>
            <button
              class="icon-button"
              type="button"
              :title="t('common.close')"
              :aria-label="t('common.close')"
              @click="closeMobileMore"
            >
              <X :size="20" />
            </button>
          </header>
          <nav class="mobile-more-links" :aria-label="t('common.more')">
            <RouterLink v-if="visibleSections.includes('forwarding')" to="/communication/forwarding" @click="closeMobileMore">
              <Send :size="21" /><span>{{ t('homesim.forwarder.title') }}</span>
            </RouterLink>
            <RouterLink
              v-for="item in mobileSecondaryNav"
              :key="item.name"
              :class="{ 'is-current': item.name === 'settings' ? inSettings : route.name === item.name }"
              :to="item.to"
              @click="closeMobileMore"
            >
              <component :is="item.icon" :size="21" />
              <span>{{ item.label }}</span>
            </RouterLink>
          </nav>
      </div>
    </OverlayDialog>

    <nav class="mobile-nav" :aria-label="t('shell.mobileNavigation')">
      <RouterLink
        v-for="item in primaryNav"
        :key="item.name"
        :class="{ 'is-current': primaryNavItemCurrent(item.name) }"
        :aria-current="primaryNavItemCurrent(item.name) ? 'page' : undefined"
        :to="item.name === 'settings' ? '/devices' : { name: item.name, params: item.params }"
        :title="item.label"
        :aria-label="item.label"
      >
        <component :is="item.icon" :size="21" />
        <span class="mobile-nav__label">{{ item.label }}</span>
        <span v-if="item.name === 'messages' && unread + missed > 0" class="handheld-count" aria-hidden="true">{{ Math.min(99, unread + missed) }}{{ unread + missed > 99 ? '+' : '' }}</span>
      </RouterLink>
      <button class="handheld-dial" type="button" :aria-label="mobileCallTitle"
        :aria-pressed="uiState.dialerOpen || activeCallPresent" @click="openMobileCall">
        <PhoneCall :size="21" aria-hidden="true" />
      </button>
    </nav>

    <DialerPanel :permanent="permanentDialer"
      :non-modal="nonModalDialer"
    />
  </div>
</template>

<style scoped>
.app-shell .mobile-nav .handheld-dial, .handheld-count { display: none; }
.mobile-nav__dial-icon {
  position: relative;
}

.mobile-nav__call-count {
  position: absolute;
  top: -7px;
  right: -10px;
  display: inline-flex;
  min-width: 18px;
  height: 18px;
  align-items: center;
  justify-content: center;
  padding: 0 4px;
  color: var(--on-accent);
  font-size: 10px;
  font-weight: 800;
  line-height: 1;
  background: var(--danger);
  border: 2px solid var(--surface);
  border-radius: var(--radius-control);
}

@media (max-width: 860px) {
  .mobile-more-sheet {
    width: 100%;
    max-height: min(480px, calc(100dvh - var(--mobile-nav-height) - 20px));
    overflow-y: auto;
  }

  .mobile-more-sheet__header {
    display: flex;
    min-height: 58px;
    align-items: center;
    justify-content: space-between;
    padding: 8px 12px 8px 18px;
    border-bottom: 1px solid var(--border);
  }

  .mobile-more-sheet__header h2 {
    margin: 0;
    font-size: 17px;
  }

  .mobile-more-links {
    display: grid;
    padding: 6px 10px 14px;
  }

  .mobile-more-links a {
    display: flex;
    min-height: 52px;
    align-items: center;
    gap: 13px;
    padding: 0 12px;
    color: var(--text);
    font-size: 14px;
    font-weight: 650;
    border-radius: var(--radius-control);
    transition:
      color var(--motion-fast) var(--ease-standard),
      background var(--motion-fast) var(--ease-standard),
      transform var(--motion-fast) var(--ease-standard);
  }

  .mobile-more-links a:hover,
  .mobile-more-links a:focus-visible,
  .mobile-more-links a.is-current {
    color: var(--accent-strong);
    background: var(--accent-soft);
  }

  .mobile-more-links a:active {
    transform: scale(0.985);
  }
}
.fleet-warning{color:#ee9b37}.safe-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(96px,1fr));gap:8px;width:100%;max-width:480px}
.safe-grid>div{padding:14px;border:1px solid var(--border);background:var(--surface);border-radius:14px;display:grid;gap:8px}
.safe-grid span{color:var(--accent);font-size:20px}
</style>
