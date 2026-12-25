export type SettingsSection =
  | 'forwarding'
  | 'call-integrations'
  | 'preferences'
  | 'security'
  | 'users'
  | 'contacts'
  | 'audio'
  | 'call-services'
  | 'node-pairing'
  | 'pairing'
  | 'devices'
  | 'f50'
  | 'airsim'
  | 'sip'
  | 'rustsimhub-bluetooth'
  | 'net-switches'
  | 'nkn-network'
  | 'nkn-node'
  | 'wireguard'
  | 'dht'
  | 'direct'
  | 'connectivity'
  | 'diagnostics'
  | 'about'

export type SettingsSectionGroup = 'general' | 'security' | 'system' | 'communication' | 'devices' | 'network'

export type SettingsVisibility = {
  isAdmin: boolean
  canPairIOS: boolean
  advancedNetwork?: boolean
  nknUnlocked?: boolean
  dhtUnlocked?: boolean
}

export const SETTINGS_SECTION_ORDER: readonly SettingsSection[] = [
  'preferences',
  'forwarding',
  'security',
  'audio',
  'call-services',
  'call-integrations',
  'pairing',
  'node-pairing',
  'contacts',
  'users',
  'devices',
  'f50',
  'airsim',
  'sip',
  'rustsimhub-bluetooth',
  'net-switches',
  'nkn-network',
  'nkn-node',
  'wireguard',
  'dht',
  'direct',
  'connectivity',
  'diagnostics',
  'about'
]

const ADMIN_ONLY_SECTIONS = new Set<SettingsSection>([
  // Forwarding is a change to the subscriber's own network service and can
  // divert every incoming call, so it is not something a non-admin user of a
  // shared gateway should be able to set.
  'call-services',
  'call-integrations',
  'node-pairing',
  'nkn-node',
  'nkn-network',
  'wireguard',
  'dht',
  'direct',
  'f50',
  // Pairs a phone that then acts for the administrator who paired it.
  'airsim',
  'sip',
  'rustsimhub-bluetooth',
  'net-switches',
  'users',
  'connectivity',
  'diagnostics',
  'about'
])

export const deviceSections = ['devices', 'f50', 'pairing', 'airsim', 'sip', 'node-pairing', 'rustsimhub-bluetooth', 'diagnostics'] as const
export const networkSections = ['net-switches', 'connectivity', 'direct', 'wireguard', 'nkn-node', 'nkn-network', 'dht'] as const

export const communicationParents = {
  forwarding: 'messages', contacts: 'contacts', audio: 'calls',
  'call-services': 'calls', 'call-integrations': 'calls'
} as const

export function communicationParent(section: string, from?: unknown) {
  if (section === 'audio' && from === 'recordings') return 'recordings'
  if (Object.hasOwn(communicationParents, section)) return communicationParents[section as keyof typeof communicationParents]
}

export function workspacePath(section: string) {
  if (section === 'devices') return '/devices'
  if (deviceSections.some(id => id === section)) return '/devices/' + section
  if (networkSections.some(id => id === section)) return '/network/' + section
  if (communicationParent(section)) return '/communication/' + section
}

export function routeSection(route: { path: string; params: Record<string, unknown> }): string {
  return String(route.params.section || ((route.path === '/devices' || route.path === '/devices/') ? 'devices' : ''))
}

export function settingsParentRoute(section: string, from: unknown) {
  if (from === 'settings') return { name: 'settings', params: { section: '' } }
  const parent = communicationParent(section, from)
  if (parent) return { name: parent }
  if (deviceSections.some(id => id !== 'devices' && id === section)) return { name: 'settings', params: { section: 'devices' } }
  if (networkSections.some(id => id === section)) return { name: 'traffic' }
  return { name: 'settings', params: { section: '' } }
}

export function settingsSectionGroup(section: SettingsSection): SettingsSectionGroup {
  if (section === 'preferences') return 'general'
  if (communicationParent(section)) return 'communication'
  if (deviceSections.some(id => id === section)) return 'devices'
  if (networkSections.some(id => id === section)) return 'network'
  if (['security', 'users'].includes(section)) return 'security'
  return 'system'
}

export function visibleSettingsSectionIDs(
  visibility: SettingsVisibility
): SettingsSection[] {
  return SETTINGS_SECTION_ORDER.filter(section => {
    if (section === 'wireguard') return visibility.isAdmin && visibility.advancedNetwork === true
    // The DHT runs by default, but it is second-line plumbing: the menu entry
    // stays out of the way until the operator asks for it by name.
    if (section === 'dht') return visibility.isAdmin && visibility.dhtUnlocked === true
    if (section === 'nkn-node' || section === 'nkn-network') {
      return visibility.isAdmin && visibility.nknUnlocked === true
    }
    if (section === 'pairing') return visibility.canPairIOS
    if (ADMIN_ONLY_SECTIONS.has(section)) return visibility.isAdmin
    return true
  })
}
