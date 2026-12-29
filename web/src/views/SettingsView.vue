<script setup lang="ts">
import { guideTitle } from '../i18n/firstRun'
import { sipText } from '../i18n/sipMessages'
import { directSubtitle, directTitle } from '../i18n/directEntry'
import { computed, defineAsyncComponent, onBeforeUnmount, ref, watch } from 'vue'
import { useAdvancedI18n as useI18n } from '../i18n/useAdvancedI18n'
import { rustSimHubBluetoothMessages } from '../i18n/rustSimHubBluetoothMessages'
import { useRoute, useRouter } from 'vue-router'
import {
  Activity,
  ArrowLeft,
  ArrowUpRight,
  Search,
  ContactRound,
  Globe2,
  Info,
  KeyRound,
  LoaderCircle,
  LogOut,
  RadioTower,
  Bluetooth,
  Cable,
  Network,
  PhoneForwarded,
  RefreshCw,
  Send,
  Wifi,
  Smartphone,
  ShieldCheck,
  SlidersHorizontal,
  UserRound,
  Volume2,
  X
} from '@lucide/vue'
import StatePanel from '../components/StatePanel.vue'
import PageContentFrame from '../components/PageContentFrame.vue'
import SettingsAsyncBoundary from '../components/settings/SettingsAsyncBoundary.vue'
import SettingsContentTransition from '../components/settings/SettingsContentTransition.vue'
import {
  communicationParent,
  routeSection,
  settingsParentRoute,
  settingsSectionGroup,
  visibleSettingsSectionIDs,
  workspacePath
} from '../components/settings/settingsNavigation'
import { nknUnlockState } from '../state/nknUnlock'
import { dhtUnlockState } from '../state/dhtUnlock'
import type {
  SettingsSection,
  SettingsSectionGroup
} from '../components/settings/settingsNavigation'
import {
  settingsSkeletonShape,
  type SettingsSkeletonShape
} from '../components/settings/settingsSkeleton'
import { fixtureMode } from '../api/client'
import { logout as logoutSession, sessionState } from '../state/session'
import { bootstrapResource, devicesResource, loadBootstrap, refreshDeviceWorkspace } from '../state/workspace'
import { deviceConfigurationResource, deviceConfigurationState, loadDeviceConfiguration } from '../state/deviceConfiguration'
import { loadNetwork, networkState } from '../state/network'
import { showError } from '../state/feedback'
import { advancedNetworkVisible } from '../state/advancedNetwork'
import { directory, directoryCopy, type DirectoryLevel } from '../components/settings/directory'

type SettingsSectionDefinition = {
  id: SettingsSection
  label: string
  description: string
  icon: typeof RadioTower
}

const loadNodePairingPanel = () => import('./NasSimHubNodesView.vue')
const NodePairingPanel = defineAsyncComponent(loadNodePairingPanel)
const loadAccountPreferencesPanel = () =>
  import('../components/AccountPreferencesPanel.vue')
const loadSecuritySettingsPanel = () =>
  import('../components/SecuritySettingsPanel.vue')
const loadUserSettingsPanel = () => import('../components/UserSettingsPanel.vue')
const loadAudioSettingsForm = () => import('../components/AudioSettingsForm.vue')
const loadAboutSettingsPanel = () => import('../components/AboutSettingsPanel.vue')
const loadContactSyncSettings = () => import('../components/ContactSyncSettings.vue')
const loadDeviceConfigurationPanel = () =>
  import('../components/DeviceConfigurationPanel.vue')
const loadDiagnosticsPanel = () => import('../components/DiagnosticsPanel.vue')
const NasPreflightPanel = defineAsyncComponent(() => import('../components/NasPreflightPanel.vue'))
const loadPairingSettingsPanel = () =>
  import('../components/PairingSettingsPanel.vue')
const loadConnectivitySettingsPanel = () =>
  import('../components/ConnectivitySettingsPanel.vue')
const loadSmsForwardPanel = () => import('../components/settings/SmsForwardPanel.vue')
const loadNetworkSwitchesPanel = () => import('../components/settings/NetworkSwitchesPanel.vue')
const loadF50DevicePanel = () => import('../components/settings/F50DevicePanel.vue')
const loadAirSIMPanel = () => import('../components/settings/AirSIMPanel.vue')
const loadSIPPanel = () => import('../components/settings/SIPPanel.vue')
const loadRustSimHubBluetoothPanel = () => import('../components/settings/RustSimHubBluetoothPanel.vue')

const AccountPreferencesPanel = defineAsyncComponent(loadAccountPreferencesPanel)
const SecuritySettingsPanel = defineAsyncComponent(loadSecuritySettingsPanel)
const UserSettingsPanel = defineAsyncComponent(loadUserSettingsPanel)
const AudioSettingsForm = defineAsyncComponent(loadAudioSettingsForm)
const HomeSIMServicesPanel = defineAsyncComponent(() => import('../components/HomeSIMServicesPanel.vue'))
const AboutSettingsPanel = defineAsyncComponent(loadAboutSettingsPanel)
const ContactSyncSettings = defineAsyncComponent(loadContactSyncSettings)
const DeviceConfigurationPanel = defineAsyncComponent(loadDeviceConfigurationPanel)
const DiagnosticsPanel = defineAsyncComponent(loadDiagnosticsPanel)
const PairingSettingsPanel = defineAsyncComponent(loadPairingSettingsPanel)
const ConnectivitySettingsPanel = defineAsyncComponent(
  loadConnectivitySettingsPanel
)
const SmsForwardPanel = defineAsyncComponent(loadSmsForwardPanel)
const NetworkSwitchesPanel = defineAsyncComponent(loadNetworkSwitchesPanel)
const F50DevicePanel = defineAsyncComponent(loadF50DevicePanel)
const AirSIMPanel = defineAsyncComponent(loadAirSIMPanel)
const SIPPanel = defineAsyncComponent(loadSIPPanel)
const RustSimHubBluetoothPanel = defineAsyncComponent(loadRustSimHubBluetoothPanel)
const loadWireGuardPanel = () => import('../components/settings/WireGuardPanel.vue')
const WireGuardPanel = defineAsyncComponent(loadWireGuardPanel)
const loadDHTPanel = () => import('../components/settings/DHTPanel.vue')
const DHTPanel = defineAsyncComponent(loadDHTPanel)
const loadDirectPanel = () => import('../components/settings/DirectPanel.vue')
const DirectPanel = defineAsyncComponent(loadDirectPanel)
const loadCallServicesPanel = () => import('../components/settings/CallServicesPanel.vue')
const CallServicesPanel = defineAsyncComponent(loadCallServicesPanel)
const loadNknNodePanel = () => import('../components/settings/NknNodePanel.vue')
const loadNknNetworkPanel = () => import('../components/settings/NknNetworkPanel.vue')
const NknNodePanel = defineAsyncComponent(loadNknNodePanel)
const NknNetworkPanel = defineAsyncComponent(loadNknNetworkPanel)
const MobileEnrollmentPanel = defineAsyncComponent(() => import('../components/MobileEnrollmentPanel.vue'))

const FirstRunGuide = defineAsyncComponent(() => import('./FirstRunGuide.vue'))
const route = useRoute()
// Remounting the panel just reads cached values and discards unsaved input.
const refreshingDevices = ref(false)
async function refreshDevices(): Promise<void> {
  if (refreshingDevices.value) return
  refreshingDevices.value = true
  try {
    await Promise.all([refreshDeviceWorkspace(), loadNetwork(true, true)])
    if (routeSection(route) !== 'devices') return
    const lineID = deviceConfigurationState.selectedLineID
    if (lineID) await loadDeviceConfiguration(lineID, true)
    const failure = bootstrapResource.error || devicesResource.error || networkState.error ||
      (lineID && deviceConfigurationState.selectedLineID === lineID && deviceConfigurationResource(lineID).error)
    if (failure && routeSection(route) === 'devices') showError(failure)
  } finally {
    refreshingDevices.value = false
  }
}
const router = useRouter()
const { t, locale } = useI18n()
const logoutPending = ref(false)
const logoutError = ref('')
const isAdmin = computed(() => sessionState.role === 'admin')
const canManageExternalAccess = isAdmin
const canPairIOS = computed(() => sessionState.iosPairingEnabled)
const sectionCatalog = computed<SettingsSectionDefinition[]>(() => [
  { id: 'node-pairing', label: t('homesim.navigation.nodePairing'), description: '', icon: RadioTower },
  { id: 'forwarding', label: t('homesim.navigation.forwarding'), description: t('homesim.navigation.forwardingHint'), icon: Send },
  { id: 'call-integrations', label: t('homesim.navigation.callIntegrations'), description: t('homesim.navigation.callIntegrationsHint'), icon: PhoneForwarded },
  { id: 'nkn-node', label: t('settings.nknNode'), description: t('settings.nknNodeDescription'), icon: Network },
  { id: 'nkn-network', label: t('settings.nknNetwork'), description: t('settings.nknNetworkDescription'), icon: Globe2 },
  { id: 'wireguard', label: 'WireGuard', description: t('homesim.advanced.text0'), icon: ShieldCheck },
  { id: 'dht', label: t('dht.title'), description: t('dht.subtitle'), icon: Network },
  { id: 'direct', label: directTitle(locale.value), description: directSubtitle(locale.value), icon: Cable },
  {
    id: 'call-services',
    label: t('settings.callServices'),
    description: t('settings.callServicesDescription'),
    icon: PhoneForwarded
  },
  {
    id: 'preferences',
    label: t('settings.system'),
    description: t('settings.systemDescription'),
    icon: SlidersHorizontal
  },
  {
    id: 'security',
    label: t('settings.account'),
    description: t('settings.accountDescription'),
    icon: ShieldCheck
  },
  {
    id: 'audio',
    label: t('settings.audio'),
    description: t('settings.audioDescription'),
    icon: Volume2
  },
  {
    id: 'pairing',
    label: t('settings.iosApp'),
    description: t('settings.iosAppDescription'),
    icon: KeyRound
  },
  {
    id: 'contacts',
    label: t('settings.contactsSync'),
    description: t('settings.contactsSyncDescription'),
    icon: ContactRound
  },
  {
    id: 'users',
    label: t('settings.users'),
    description: t('settings.usersDescription'),
    icon: UserRound
  },
  {
    id: 'devices',
    label: t('settings.devices'),
    description: t('settings.devicesDescription'),
    icon: RadioTower
  },
  {
    id: 'f50',
    label: t('settings.f50'),
    description: t('settings.f50Description'),
    icon: Wifi
  },
  {
    id: 'airsim',
    label: t('settings.airsim'),
    description: t('settings.airsimDescription'),
    icon: Smartphone
  },
  {
    id: 'sip',
    label: sipText(locale.value, 'SIP phones'),
    description: sipText(locale.value, 'Household extensions, SIM routes and incoming ring groups'),
    icon: PhoneForwarded
  },
  {
    id: 'rustsimhub-bluetooth',
    label: rustSimHubBluetoothMessages(locale.value).title,
    description: rustSimHubBluetoothMessages(locale.value).description,
    icon: Bluetooth
  },
  {
    id: 'net-switches',
    label: t('settings.netSwitches'),
    description: t('settings.netSwitchesDescription'),
    icon: Network
  },
  {
    id: 'connectivity',
    label: t('settings.tls'),
    description: t('settings.tlsDescription'),
    icon: Globe2
  },
  {
    id: 'diagnostics',
    label: t('settings.diagnostics'),
    description: t('settings.diagnosticsDescription'),
    icon: Activity
  },
  {
    id: 'about',
    label: t('settings.about'),
    description: t('settings.aboutDescription'),
    icon: Info
  }
])
const sections = computed<SettingsSectionDefinition[]>(() => {
  const catalog = new Map(sectionCatalog.value.map(section => [section.id, section]))
  return visibleSettingsSectionIDs({
    isAdmin: isAdmin.value,
    canPairIOS: canPairIOS.value,
    advancedNetwork: advancedNetworkVisible.value,
    nknUnlocked: nknUnlockState.unlocked,
    dhtUnlocked: dhtUnlockState.unlocked
  })
    .map(sectionID => catalog.get(sectionID))
    .filter((section): section is SettingsSectionDefinition => section !== undefined)
})
const settingsQuery = ref('')
const labels = computed(() => directoryCopy(locale.value))
const level = ref<DirectoryLevel>('all')
const levels: DirectoryLevel[] = ['all', 'basic', 'advanced']
function scopeLabel(id: SettingsSection) {
  const scope = id === 'forwarding' && !isAdmin.value ? ['account'] as const : directory[id].scope
  return scope.map(k => labels.value[k]).join(' · ')
}
function levelLabel(id: SettingsSection) {
  return directory[id].advanced ? 'advanced' : 'basic'
}
const hasAdvanced = computed(() => sections.value.some(s => directory[s.id].advanced))
watch(hasAdvanced, available => { if (!available) level.value = 'all' })
const searchInput = ref<HTMLInputElement | null>(null)
const mobile = window.matchMedia('(max-width: 860px)')
const compact = ref(mobile.matches)
function updateCompact() {
  compact.value = mobile.matches
}
mobile.addEventListener('change', updateCompact)
onBeforeUnmount(() => mobile.removeEventListener('change', updateCompact))

// Filter the permission-checked catalog once. Shortcuts to other workspaces
// use the same visibility rules as the full navigation, even during search.
const groupIDs: SettingsSectionGroup[] = ['general', 'security', 'communication', 'devices', 'network', 'system']
const searchTerms = computed(() => normalize(settingsQuery.value).split(/\s+/).filter(Boolean))
function normalize(text: string): string {
  return text.normalize('NFKC').trim().toLowerCase()
}
const searchAliases = computed<Partial<Record<SettingsSection, string[]>>>(() => ({
  preferences: [t('homesim.light'), t('homesim.dark'), t('runtimeStatus.avatarTitle'), t('account.profileContactDescription'), t('settings.logout')],
  security: [t('account.changePassword'), t('account.signedInDevices')],
  forwarding: [
    t('settings.telegramDescription'), t('settings.smsForward'), 'SMS',
    ...(isAdmin.value ? [t('settings.smsForwardDescription'), t('settings.barkDescription'), 'ServerChan', 'PushPlus'] : [])
  ],
  audio: ['mic', t('audio.levelsDescription'), t('audio.microphone'), t('audio.speaker'), t('audio.recordingPlaybackVolume')],
  connectivity: ['TLS', 'WebRTC'],
  'rustsimhub-bluetooth': ['BLE', 'Bluetooth'],
  devices: ['SIM', 'USB', 'LTE', 'VoLTE']
}))
const sectionGroups = computed(() => {
  const groupTitles: Record<SettingsSectionGroup, string> = {
    general: t('workspaceRedesign.settings.general'),
    security: t('workspaceRedesign.settings.security'),
    communication: t('workspaceRedesign.communication'),
    devices: t('settings.devices'),
    network: t('workspaceRedesign.network'),
    system: t('homesim.system')
  }
  return groupIDs.map(group => ({
    id: group,
    label: groupTitles[group],
    sections: sections.value.filter(section => {
      if (settingsSectionGroup(section.id) !== group) return false
      if (level.value !== 'all' && levelLabel(section.id) !== level.value) return false
      if (!searchTerms.value.length) return true
      const fields = [groupTitles[group], section.id, section.label, section.description,
        directory[section.id].keywords, labels.value[levelLabel(section.id)], scopeLabel(section.id),
        ...(searchAliases.value[section.id] || [])]
      const index = normalize(fields.join(' '))
      return searchTerms.value.every(term => index.includes(term))
    })
  })).filter(group => group.sections.length > 0)
})
function clearSearch() {
  settingsQuery.value = ''
  searchInput.value?.focus()
}
function openSearchResult(event: KeyboardEvent) {
  const result = sectionGroups.value[0]?.sections[0]
  if (event.isComposing || !searchTerms.value.length || !result) return
  void router.push(sectionRoute(result.id))
  settingsQuery.value = ''
}
const selectedSection = computed<SettingsSection | ''>(() => {
  // On a phone the root route is the directory, not a hidden preferences
  // form. Avoid mounting its contact and profile loaders until it is opened.
  if (compact.value && !routeSection(route)) return ''
  const value = routeSection(route) || 'preferences'
  return sections.value.some(section => section.id === value) ? (value as SettingsSection) : ''
})
const externalGroup = computed(() => selectedSection.value && settingsSectionGroup(selectedSection.value))
const showSettingsNav = computed(() => !['devices', 'network', 'communication'].includes(externalGroup.value))
const current = computed(() => sections.value.find(section => section.id === selectedSection.value))
const showBack = computed(() => {
  if (selectedSection.value === 'users') return settingsSkeletonHasSelection.value
  if (selectedSection.value === 'devices') return !!route.query.device || route.query.from === 'settings'
  return !showSettingsNav.value
})
const parentLabel = computed(() => {
  if (selectedSection.value === 'users' && settingsSkeletonHasSelection.value) return t('settings.users')
  if (selectedSection.value === 'devices' && route.query.device) return t('settings.devices')
  if (route.query.from === 'settings') return t('settings.title')
  const parent = communicationParent(selectedSection.value, route.query.from)
  if (parent) return t('shell.' + parent)
  if (externalGroup.value === 'devices' && selectedSection.value !== 'devices') return t('settings.devices')
  if (externalGroup.value === 'network') return t('workspaceRedesign.network')
  return t('settings.title')
})
const parentDestination = computed(() => settingsParentRoute(selectedSection.value, route.query.from))
const settingsLoadingShape = computed<SettingsSkeletonShape>(() =>
  settingsSkeletonShape(selectedSection.value)
)
const settingsSkeletonHasSelection = computed(() => {
  if (selectedSection.value === 'users') {
    return typeof route.query.user === 'string' || route.query.newUser === '1'
  }
  return false
})

watch(
  selectedSection,
  section => {
    if (section === 'devices') void loadBootstrap()
  },
  { immediate: true }
)

watch(
  [() => route.params.section, () => sessionState.role, canPairIOS, sections],
  ([value]) => {
    const section = String(value || '')
    let destination: SettingsSection | '' = ''
    if (section === 'account') {
      destination = sessionState.role === 'admin' ? 'users' : 'preferences'
    } else if (section === 'external-access') {
      destination = canManageExternalAccess.value
        ? 'connectivity'
        : canPairIOS.value
          ? 'pairing'
          : ''
    } else if (section === 'web-certificate') {
      destination = canManageExternalAccess.value ? 'connectivity' : ''
    } else if (section === 'ios') {
      destination = canPairIOS.value ? 'pairing' : ''
    }
    if (!destination) {
      if (section && !sections.value.some(item => item.id === section)) {
        void router.replace({ name: 'settings', params: { section: '' } })
      }
      return
    }
    void router.replace({
      name: 'settings',
      params: { section: destination },
      query: route.query
    })
  },
  { immediate: true }
)

function sectionRoute(section: SettingsSection) {
  const path = workspacePath(section)
  if (path) return { path, query: { from: 'settings' } }
  return { name: 'settings', params: { section }, query: {} }
}


function preloadSection(section: SettingsSection): void {
  const loader = (() => {
    switch (section) {
      case 'node-pairing': return loadNodePairingPanel
      case 'forwarding': return loadSmsForwardPanel
      case 'call-integrations': return () => import('../components/HomeSIMServicesPanel.vue')
      case 'preferences':
        return loadAccountPreferencesPanel
      case 'security':
        return loadSecuritySettingsPanel
      case 'users':
        return loadUserSettingsPanel
      case 'contacts':
        return loadContactSyncSettings
      case 'audio':
        return loadAudioSettingsForm
      case 'devices':
        return loadDeviceConfigurationPanel
      case 'f50':
        return loadF50DevicePanel
      case 'airsim':
        return loadAirSIMPanel
      case 'sip':
        return loadSIPPanel
      case 'rustsimhub-bluetooth':
        return loadRustSimHubBluetoothPanel
      case 'net-switches':
        return loadNetworkSwitchesPanel
      case 'wireguard':
        return loadWireGuardPanel
      case 'dht':
        return loadDHTPanel
      case 'direct':
        return loadDirectPanel
      case 'call-services':
        return loadCallServicesPanel
      case 'nkn-node':
        return loadNknNodePanel
      case 'nkn-network':
        return loadNknNetworkPanel
      case 'pairing':
        return loadPairingSettingsPanel
      case 'connectivity':
        return loadConnectivitySettingsPanel
      case 'diagnostics':
        return loadDiagnosticsPanel
      case 'about':
        return loadAboutSettingsPanel
    }
  })()
  void loader?.().catch(() => undefined)
}

function backToSettings(): void {
  if (selectedSection.value === 'devices' && route.query.device) {
    void router.push({ name: 'settings', params: { section: 'devices' }, query: { ...route.query, device: undefined } })
    return
  }
  if (
    selectedSection.value === 'users' &&
    (typeof route.query.user === 'string' || route.query.newUser === '1')
  ) {
    void router.push({
      name: 'settings',
      params: { section: 'users' },
      query: { ...route.query, user: undefined, newUser: undefined }
    })
    return
  }
  void router.push(parentDestination.value)
}

async function logout(): Promise<void> {
  if (logoutPending.value) return
  logoutPending.value = true
  logoutError.value = ''
  try {
    await logoutSession()
    await router.replace({ name: 'login' })
  } catch (error) {
    logoutError.value =
      error instanceof Error ? error.message : t('settings.logoutFailed')
  } finally {
    logoutPending.value = false
  }
}

</script>

<template>
  <FirstRunGuide v-if="isAdmin && route.query.guide === '1'" :key="sessionState.userID" />
  <section v-else class="settings-workspace" :class="{ 'settings-workspace--users': selectedSection === 'users' }">
    <div v-if="showSettingsNav" v-show="!compact || !selectedSection" class="settings-navigation">
      <header class="settings-tools">
        <h1>{{ t('settings.title') }}</h1>
        <button v-if="isAdmin" class="guide-entry" type="button" @click="router.push('/settings?guide=1')">{{ guideTitle(locale) }}</button>
        <div class="settings-search">
          <Search :size="16" aria-hidden="true" />
          <input
            ref="searchInput"
            v-model="settingsQuery"
            type="search"
            :placeholder="t('homesim.settingsSearch')"
            :aria-label="t('homesim.settingsSearch')"
            @keydown.esc="clearSearch"
            @keydown.enter="openSearchResult"
          />
          <button v-if="settingsQuery" type="button" :aria-label="t('common.clearSearch')" @click="clearSearch">
            <X :size="15" />
          </button>
        </div>
        <div v-if="hasAdvanced" class="settings-levels" role="group" :aria-label="labels.level">
          <button v-for="key in levels" :key="key" type="button" :aria-pressed="key === level" @click="level = key">
            {{ labels[key] }}
          </button>
        </div>
      </header>

      <nav class="workspace-section-nav settings-groups" :aria-label="t('settings.title')">
        <p v-if="searchTerms.length && sectionGroups.length" role="status">
          {{ sectionGroups.reduce((count, group) => count + group.sections.length, 0) }} {{ labels.matches }}
        </p>
        <section v-for="group in sectionGroups" :key="group.id" :aria-labelledby="'settings-group-' + group.id">
          <h2 :id="'settings-group-' + group.id">{{ group.label }}</h2>
          <RouterLink
            v-for="section in group.sections" :key="section.id"
            :to="sectionRoute(section.id)"
            :class="{ 'is-current': selectedSection === section.id }"
            :aria-current="selectedSection === section.id ? 'page' : undefined"
            :title="section.description || section.label"
            @click="settingsQuery = ''"
            @focus="preloadSection(section.id)" @pointerenter="preloadSection(section.id)"
          >
            <component :is="section.icon" :size="17" aria-hidden="true" />
            <span class="settings-link-copy">
              <span>{{ section.label }}</span>
              <span class="directory-scope" :aria-label="labels.scope + ' · ' + scopeLabel(section.id)">
                {{ scopeLabel(section.id) }}
              </span>
              <small v-if="section.description">{{ section.description }}</small>
            </span>
            <ArrowUpRight v-if="workspacePath(section.id)" class="settings-jump" :size="14" aria-hidden="true" />
          </RouterLink>
        </section>
        <p v-if="!sectionGroups.length" role="status">
          {{ t('homesim.settingsNoResults') }}
          <button v-if="level !== 'all'" class="text-button" type="button" @click="level = 'all'">{{ labels.search }}</button>
        </p>
      </nav>
      <footer class="settings-account">
        <span class="settings-account__icon"><UserRound :size="19" /></span>
        <span class="settings-account__identity">
          <strong>{{ sessionState.username || t('settings.account') }}</strong>
          <small>
            {{
              sessionState.role === 'admin'
                ? t('settings.administratorAccount')
                : t('settings.memberAccount')
            }}
          </small>
          <small v-if="logoutError" class="settings-account__error" role="alert">
            {{ logoutError }}
          </small>
        </span>
        <button
          class="icon-button"
          type="button"
          :title="t('settings.logout')"
          :aria-label="t('settings.logout')"
          :disabled="fixtureMode || logoutPending"
          @click="logout"
        >
          <LoaderCircle v-if="logoutPending" class="spin" :size="19" />
          <LogOut v-else :size="19" />
        </button>
      </footer>
    </div>

    <article v-if="!compact || selectedSection" class="settings-detail-pane">
      <template v-if="selectedSection && current">
        <header class="settings-detail-header" :class="{ 'with-refresh': selectedSection === 'devices' }">
          <button v-if="showBack || selectedSection === 'users'" type="button"
            :class="{ 'only-narrow': !showBack }"
            class="section-back" @click="backToSettings">
            <ArrowLeft :size="16" />{{ t('homesim.navigation.back', { page: parentLabel }) }}
          </button>
          <div class="settings-heading">
            <h2>{{ current.label }}</h2>
            <span class="directory-scope">{{ labels[levelLabel(current.id)] }} · {{ labels.scope }} · {{ scopeLabel(current.id) }}</span>
            <p v-if="showSettingsNav && current.description">{{ current.description }}</p>
          </div>
          <button v-if="selectedSection === 'devices'" class="secondary-button device-refresh" type="button"
            :aria-busy="refreshingDevices" :disabled="refreshingDevices" @click="refreshDevices">
            <RefreshCw :class="{ spin: refreshingDevices }" :size="15" />{{ t('common.refresh') }}
          </button>
        </header>

        <SettingsContentTransition :content-key="selectedSection">
          <SettingsAsyncBoundary
            :loading-title="t('common.loading')"
            :loading-shape="settingsLoadingShape"
            :has-selection="settingsSkeletonHasSelection"
          >
            <div v-if="selectedSection === 'forwarding'" class="settings-content">
              <PageContentFrame mode="reading"><SmsForwardPanel :key="sessionState.userID + ':' + sessionState.role" /></PageContentFrame>
            </div>
            <div v-else-if="selectedSection === 'node-pairing'" class="settings-content"><NodePairingPanel /></div>
            <div v-else-if="selectedSection === 'preferences'" class="settings-content preferences-content">
              <PageContentFrame mode="reading">
                <AccountPreferencesPanel />
              </PageContentFrame>
            </div>

            <div v-else-if="selectedSection === 'security'" class="settings-content">
              <PageContentFrame mode="reading">
                <SecuritySettingsPanel />
              </PageContentFrame>
            </div>

            <div
              v-else-if="selectedSection === 'users'"
              class="settings-content settings-content--master-detail"
            >
              <UserSettingsPanel />
            </div>

            <div v-else-if="selectedSection === 'contacts'" class="settings-content">
              <PageContentFrame mode="reading">
                <ContactSyncSettings />
              </PageContentFrame>
            </div>

            <div v-else-if="selectedSection === 'audio'" class="settings-content">
              <PageContentFrame mode="reading">
                <AudioSettingsForm />

              </PageContentFrame>
            </div>

            <div
              v-else-if="selectedSection === 'devices'"
              class="settings-content settings-content--master-detail"
            >
              <DeviceConfigurationPanel />
            </div>

            <div v-else-if="selectedSection === 'f50'" class="settings-content">
              <PageContentFrame mode="reading">
                <F50DevicePanel />
              </PageContentFrame>
            </div>

            <div v-else-if="selectedSection === 'airsim'" class="settings-content">
              <PageContentFrame mode="reading">
                <AirSIMPanel />
              </PageContentFrame>
            </div>

            <div v-else-if="selectedSection === 'sip'" class="settings-content">
              <PageContentFrame mode="reading">
                <SIPPanel />
              </PageContentFrame>
            </div>

            <div v-else-if="selectedSection === 'rustsimhub-bluetooth'" class="settings-content">
              <PageContentFrame mode="reading"><RustSimHubBluetoothPanel /></PageContentFrame>
            </div>

            <div v-else-if="selectedSection === 'net-switches'" class="settings-content">
              <PageContentFrame mode="reading">
                <NetworkSwitchesPanel />
              </PageContentFrame>
            </div>

            <div v-else-if="selectedSection === 'nkn-node'" class="settings-content">
              <PageContentFrame mode="reading"><NknNodePanel /></PageContentFrame>
            </div>
            <div v-else-if="selectedSection === 'nkn-network'" class="settings-content">
              <PageContentFrame mode="reading"><NknNetworkPanel /></PageContentFrame>
            </div>
            <div v-else-if="selectedSection === 'wireguard'" class="settings-content">
              <PageContentFrame mode="reading"><WireGuardPanel /></PageContentFrame>
            </div>
            <div v-else-if="selectedSection === 'dht'" class="settings-content">
              <PageContentFrame mode="reading"><DHTPanel /></PageContentFrame>
            </div>
            <div v-else-if="selectedSection === 'direct'" class="settings-content">
              <PageContentFrame mode="reading"><DirectPanel /></PageContentFrame>
            </div>
            <div v-else-if="selectedSection === 'call-integrations'" class="settings-content">
              <PageContentFrame mode="reading"><HomeSIMServicesPanel /></PageContentFrame>
            </div>
            <div v-else-if="selectedSection === 'call-services'" class="settings-content">
              <PageContentFrame mode="reading"><CallServicesPanel /></PageContentFrame>
            </div>

            <div v-else-if="selectedSection === 'pairing'" class="settings-content">
              <PageContentFrame mode="reading">
                <MobileEnrollmentPanel />
                <details class="homesim-sim-notice"><summary class="ui-disclosure-summary">{{ t('homesim.advanced.text7') }}</summary><PairingSettingsPanel /></details>
              </PageContentFrame>
            </div>

            <div v-else-if="selectedSection === 'connectivity'" class="settings-content">
              <PageContentFrame mode="reading">
                <ConnectivitySettingsPanel />
              </PageContentFrame>
            </div>

            <div v-else-if="selectedSection === 'diagnostics'" class="settings-content">
              <PageContentFrame mode="fluid">

                <NasPreflightPanel />
                <DiagnosticsPanel />
              </PageContentFrame>
            </div>

            <div v-else-if="selectedSection === 'about'" class="settings-content">
              <PageContentFrame mode="reading">
                <AboutSettingsPanel />
              </PageContentFrame>
            </div>
          </SettingsAsyncBoundary>
        </SettingsContentTransition>
      </template>

      <StatePanel v-else state="empty" :title="t('settings.selectSetting')" />
    </article>
  </section>
</template>

<style scoped>
.settings-workspace {
  display: flex;
  height: 100%;
  min-width: 0;
  min-height: 0;
}
.settings-navigation, .settings-detail-pane {
  display: flex;
  min-height: 0;
  min-width: 0;
  flex-direction: column;
}
.settings-detail-pane { flex: 1; }
.settings-navigation {
  flex: 0 0 clamp(208px, 22%, 280px);
  border-inline-end: 1px solid var(--border);
  background: var(--surface);
}
.guide-entry { color: var(--accent); font-weight: 600; min-height: 38px; margin-block-end: 6px; }
.settings-tools { padding: 20px 16px 12px; }
.settings-tools h1 { margin: 0 0 16px 4px; font-size: 1.22rem; }
.settings-search { position: relative; color: var(--muted); }
.settings-search svg { flex-shrink: 0; }
.settings-search > svg, .settings-search button {
  position: absolute;
  inset-block: 0;
  margin-block: auto;
}
.settings-search > svg { inset-inline-start: 12px; pointer-events: none; }
.settings-search:focus-within { color: var(--accent-strong); }
.settings-search input {
  min-width: 0;
  width: 100%;
  height: 40px;
  padding-inline: 35px;
  color: var(--text);
  font-size: .8125rem;
  border: 1px solid var(--border);
}
.settings-search input::-webkit-search-cancel-button { display: none; }
.settings-search button {
  display: grid;
  place-items: center;
  inset-inline-end: 2px;
  width: 34px;
  height: 34px;
  border-radius: 9px;
  background: transparent;
  color: var(--muted-strong);
}
.settings-search button:hover { background: var(--surface-hover); }
.settings-levels {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  padding: 3px;
  border-radius: 12px;
  margin-top: 10px;
  background: var(--surface-subtle);
  border: 1px solid var(--border);
}
.settings-levels button {
  overflow-wrap: anywhere;
  font-size: .78rem;
  border-radius: 9px;
  background: transparent;
  color: var(--muted-strong);
  min-height: 34px;
}
.settings-levels [aria-pressed="true"] {
  background: var(--surface);
  box-shadow: var(--elevation-sm);
  color: var(--accent-strong);
  font-weight: 650;
}
.directory-scope { display: block; margin-top: 3px; color: var(--muted); font-size: .72rem; line-height: 1.4; font-weight: 500; text-wrap: balance; word-break: keep-all; }
.settings-heading .directory-scope { color: var(--accent-strong); }
.settings-navigation .settings-groups {
  display: block;
  flex: 1;
  min-height: 0;
  overflow: hidden auto;
  overscroll-behavior: contain;
  padding: 0 12px 18px;
  border: 0;
  background: transparent;
}
.settings-groups section + section { margin-top: 12px; }
.settings-groups h2 {
  padding: 7px 10px;
  margin: 0;
  font-size: .72rem;
  font-weight: 600;
  letter-spacing: .035em;
  color: var(--muted);
}
.settings-groups a {
  display: flex;
  min-height: 40px;
  gap: 10px;
  align-items: center;
  padding: 6px 11px;
  font-weight: 500;
  border-radius: 10px;
  text-decoration: none;
}
.settings-groups a svg { flex: none; color: var(--muted); }
.settings-groups a.is-current { font-weight: 650; color: var(--accent-strong); background: var(--accent-soft); }
.settings-groups a:is(.is-current, :hover) svg { color: var(--accent-strong); }
.settings-link-copy { min-width: 0; flex: 1; white-space: normal; overflow-wrap: anywhere; }
.settings-link-copy small { display: none; }
.settings-groups > p { padding: 12px; font-size: .83rem; line-height: 1.7; color: var(--muted); }
.settings-account__icon { color: var(--accent-strong); background: var(--accent-soft); }
.settings-account .icon-button:hover { color: var(--danger); background: var(--danger-soft); }
.section-back {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 8px 10px;
  border-radius: 9px;
  font-size: .8125rem;
  color: var(--muted-strong);
  background: var(--surface-subtle);
}
.section-back:hover { color: var(--accent-strong); background: var(--accent-soft); }
.section-back.only-narrow { display: none; }
.settings-detail-header {
  padding: 14px 24px;
  flex-wrap: wrap;
  gap: 12px;
  background: var(--surface);
}
.settings-heading { min-width: 0; flex: 1 1 120px; }
.settings-heading p { margin: 4px 0 0; font-size: .78rem; color: var(--muted); }
.device-refresh { margin-inline-start: auto; }
.settings-content {
  flex: 1 1 auto;
  overscroll-behavior: contain;
  container-type: inline-size;
}
.settings-content.settings-content--master-detail {
  display: flex;
  min-height: 0;
  padding: 0;
  overflow: hidden;
}
.preferences-content .page-content-frame, .settings-detail-pane :deep(.security-settings-panel) {
  max-width: var(--settings-preference-content-max);
  margin-inline: auto;
}
.preferences-content :deep(.account-settings-panel) {
  border: 1px solid var(--border);
  border-radius: 14px;
  background: var(--surface);
  padding-inline: clamp(12px, 3cqi, 24px);
}
.preferences-content :deep(.settings-preference-row) { padding-block: 12px; }
.preferences-content :deep(.settings-preference-row:last-child) { border-bottom: 0; }
.settings-detail-pane :deep(.security-settings-panel) {
  grid-template-columns: minmax(0, 1fr);
  gap: 16px;
}
.settings-detail-pane :deep(.security-settings-panel .security-identity),
.settings-detail-pane :deep(.security-settings-panel .account-security) {
  border: 1px solid var(--border);
  border-radius: 14px;
  padding: 16px;
  background: var(--surface);
}
.settings-detail-pane :deep(.account-security .account-security__form) { max-width: none; }
.settings-detail-pane :deep(.security-settings-panel .account-sessions) { grid-template-columns: minmax(0, 1fr); }
.settings-detail-pane :deep(.account-sessions .settings-control-row__identity) { max-width: 100%; }
.settings-detail-pane :deep(.account-sessions .settings-control-row small) { white-space: normal; overflow-wrap: anywhere; }

/* Module tabs sit below the selected line. Keep the selector readable at
   laptop widths and make the detail tabs wrap rather than hiding actions. */
.settings-detail-pane :deep(.device-workspace__selector) {
  --device-workspace-gutter: 14px;
  background: var(--background);
}
.settings-detail-pane :deep(.module-grid .module-card) { max-width: none; }
.settings-detail-pane :deep(.module-card .module-card__main) { padding: 14px; }
.settings-detail-pane :deep(.module-card .module-card__facts) {
  gap: 9px;
  padding: 10px;
}
.settings-detail-pane :deep(.module-card .module-card__facts dd) { font-size: .8rem; }
.settings-detail-pane :deep(.module-card__imei-fact .sensitive-value) { gap: 1px; }
.settings-detail-pane :deep(.module-card .module-card__footer) {
  min-height: 48px;
  flex-basis: auto;
  padding: 8px 12px;
}
.settings-detail-pane :deep(.module-card .module-card__capabilities) { flex-wrap: wrap; }
.settings-detail-pane :deep(.module-name-edit-button),
.settings-detail-pane :deep(.module-name-editor button) { background: var(--surface-hover); }
.settings-detail-pane :deep(.device-detail .device-tabs) {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 84px), 1fr));
  gap: 5px;
  padding-block: 8px;
}
.settings-detail-pane :deep(.device-tabs button) {
  min-width: 0;
  min-height: 38px;
  padding: 5px 4px;
  overflow-wrap: anywhere;
  background: transparent;
  color: var(--muted-strong);
  border: 1px solid transparent;
  border-radius: 9px;
}
.settings-detail-pane :deep(.device-tabs button:hover) { background: var(--surface-hover); }
.settings-detail-pane :deep(.device-tabs button.is-selected) {
  background: var(--accent-soft);
  color: var(--accent-strong);
  border-color: var(--accent-border);
  font-weight: 650;
}
@media (min-width: 861px) {
  .settings-workspace .settings-detail-pane .settings-content :deep(.device-workspace) {
    grid-template-columns: clamp(264px, 31%, 390px) minmax(0, 1fr);
    --device-workspace-gutter: clamp(14px, 2vw, 28px);
  }
}
@container (max-width: 380px) {
  .settings-detail-pane :deep(.module-card .module-card__capabilities > span) {
    width: 23px;
    gap: 0;
    justify-content: center;
    font-size: 0;
  }
  .settings-detail-pane :deep(.module-card__capabilities > span svg) { width: 17px; height: 17px; }
}
@container (max-width: 290px) {
  .settings-detail-pane :deep(.module-card .module-card__main) { padding: 10px; }
  .settings-detail-pane :deep(.module-card .module-card__facts) { padding: 8px; }
  .settings-detail-pane :deep(.module-card .module-card__facts dd) { font-size: .76rem; }
  .settings-detail-pane :deep(.module-card .module-card__capabilities) { gap: 4px; }
}
@media (min-width: 861px) and (max-width: 1100px) {
  /* The user editor already owns a list and detail pane. Leave room for both. */
  .settings-workspace--users .settings-navigation { display: none; }
  .section-back.only-narrow { display: inline-flex; }
  .settings-detail-pane :deep(.device-detail .device-tabs) { grid-template-columns: repeat(3, minmax(0, 1fr)); }
}
@media (max-width: 860px) {
  .settings-navigation { flex: 1; border: 0; background: var(--background); }
  .settings-tools { padding: 14px 14px 8px; }
  .settings-tools h1 { display: none; }
  .settings-search input { height: 44px; font-size: 1rem; }
  .settings-levels button { min-height: 42px; }
  .settings-navigation .settings-groups { padding-inline: 14px; }
  .settings-groups h2 { padding: 8px 3px; font-size: .8rem; }
  .settings-groups a {
    border-radius: 0;
    padding: 11px 14px;
    min-height: 52px;
    background: var(--surface);
    color: var(--text);
    font-size: .9rem;
    border: 1px solid var(--border);
  }
  .settings-groups a:first-of-type { border-radius: 14px 14px 0 0; }
  .settings-groups a:last-of-type { border-radius: 0 0 14px 14px; }
  .settings-groups a:only-of-type { border-radius: 14px; }
  .settings-groups a + a { border-block-start: 0; }
  .settings-groups a svg:not(.settings-jump) { color: var(--accent-strong); }
  .settings-link-copy small {
    display: block;
    margin-top: 4px;
    color: var(--muted);
    line-height: 1.5;
    font-size: .75rem;
  }
  .settings-account { background: var(--surface); }
  .settings-detail-header.with-refresh { display: flex; min-height: 0; padding: 6px 14px; }
  .settings-detail-header :is(.settings-heading, .section-back) { display: none; }
  .settings-detail-pane :deep(.device-detail .device-tabs) { grid-template-columns: repeat(3, minmax(0, 1fr)); }
}
@media (max-width: 860px) and (max-height: 450px) {
  .settings-tools { display: flex; align-items: center; gap: 6px; padding-block: 6px; }
  .settings-levels { margin-top: 0; flex: 1; }
  .settings-levels button { min-height: 36px; }
  .settings-search { flex: 1; min-width: 0; }
}
</style>
