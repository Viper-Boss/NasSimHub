import type { Device, LineSummary } from '../api/types'

export type Point = {
  at: string
  cpu: number | null
  temperature: number | null
  memory: number | null
  signal: number | null
  rsrp?: number | null
  free: number | null
  uptime: number
}
import type { Stability } from './nodeStability'
export type Vitals = {
  stability?: Stability
  active: boolean
  registered: boolean
  online: number | null
  temperature: number | null
  signal: number | null
  rsrp: number | null
  ims: 'volte' | 'vowifi' | 'unregistered' | 'unknown' | 'no_imsa' | 'error' | 'registering' | 'checking' | 'unavailable'
  checked?: string
  epoch?: number
  roaming?: boolean
  alerts: string[]
  history: Point[]
  seen?: string
}
type Route = { address?: string }
type Peer = {
  id: string
  line_epoch: number
  online?: boolean
  registered?: boolean
  last_seen?: string
  resources?: { temperature_c?: number | null }
  diagnostics?: Stability & {
    voice?: string; voice_at?: string; voice_roaming?: boolean; alerts?: string[]; history?: Point[] | null
    online_seconds?: number; signal?: number | null; rsrp?: number | null
  }
  paths?: { wifi?: Route; usb?: Route }
}

function measurement(n: unknown, min: number, max: number) {
  return typeof n === 'number' && Number.isFinite(n) && n >= min && n <= max ? n : null
}

export function validRsrp(value: unknown) {
  return measurement(value, -160, -40)
}

// UI bands only. Keep the modem reading and its original unit for diagnostics.
export function homeSignalBars(quality: unknown, power?: unknown) {
  const percent = measurement(quality, 0, 100)
  if (percent !== null) return Math.ceil(percent / 25)
  const rsrp = validRsrp(power)
  if (rsrp === null) return null
  return rsrp >= -90 ? 4 : rsrp >= -100 ? 3 : rsrp >= -110 ? 2 : 1
}

// Prefer reported quality, including a real 0%. Never synthesize a
// percentage from LTE reference signal power or fall back to old samples.
export function nodeSignal(vitals: Vitals) {
  if (!vitals.registered) return null
  if (vitals.signal != null) return vitals.signal + '%'
  return vitals.rsrp != null ? vitals.rsrp + ' dBm' : null
}

function snapshot(peer: Peer, history: boolean): Vitals {
  const active = peer.diagnostics?.layers ? peer.diagnostics.layers.management === "online" : peer.online === true
  const registered = active && peer.registered === true
  const d = peer.diagnostics
  const ims = registered && d?.voice
  return {
    active, registered, seen: peer.last_seen,
    ...(d?.availability && history ? { stability: { layers:d.layers, incidents:d.incidents, availability: d.availability, system_health: active ? d.system_health : undefined } } : {}),
    online: active ? measurement(d?.online_seconds, 0, Number.MAX_SAFE_INTEGER) : null,
    temperature: active ? measurement(peer.resources?.temperature_c, -80, 150) : null,
    signal: registered ? measurement(d?.signal, 0, 100) : null,
    rsrp: registered ? validRsrp(d?.rsrp) : null,
    ims: ims === 'volte' || ims === 'vowifi' || ims === 'unregistered' || ims === 'error' || ims === 'checking' || ims === 'registering' || ims === 'no_imsa' || ims === 'unavailable' ? ims : 'unknown',
    epoch: peer.line_epoch, roaming: registered && d?.voice_roaming === true,
    checked: registered && d?.voice_at && Number.isFinite(Date.parse(d.voice_at)) ? d.voice_at : undefined,
    alerts: !active ? ['offline'] : Array.isArray(d?.alerts) ? d.alerts.filter(k => typeof k === 'string') : [],
    history: history && Array.isArray(d?.history) ? d.history.slice(-120).filter(p => p && Number.isFinite(Date.parse(p.at))) : []
  }
}

export function readModuleRoutes(payload: unknown, includeHistory = false) {
  const peers = (payload as { devices?: Peer[] } | null)?.devices
  const routes = new Map<string, { iccid: string; ip: string; usb: boolean; vitals: Vitals }>()
  if (!Array.isArray(peers)) return routes
  for (const peer of peers) {
    if (!peer?.id || !Number.isSafeInteger(peer.line_epoch)) continue
    const wifi = peer.paths?.wifi?.address?.trim()
    const usb = peer.paths?.usb?.address?.trim()
    // Keep only the display fields. Never retain certificate pins in view state.
    routes.set(peer.id, {
      iccid: 'rsh:' + peer.id + ':' + peer.line_epoch,
      ip: wifi || usb || '',
      usb: !wifi && Boolean(usb),
      vitals: snapshot(peer, includeHistory)
    })
  }
  return routes
}

export function moduleRows(
  lines: LineSummary[],
  devices: Device[],
  routes: ReturnType<typeof readModuleRoutes>,
  admin: boolean
) {
  const byID = new Map(devices.map(device => [device.imei, device]))
  return lines.map(line => {
    const id = line.device_imei
    const device = id ? byID.get(id) : undefined
    const remote = line.iccid.startsWith('rsh:')
    const route = admin && remote ? routes.get(id) : undefined
    // A newer transport snapshot can arrive before bootstrap after a SIM swap.
    const changed = route && route.iccid !== line.iccid
    const sim = device?.sim
    const sameCard = device?.sim_inserted && line.iccid &&
      device.current_iccid === line.iccid && sim?.iccid === line.iccid
    const number = changed ? '' : line.phone_number.trim() ||
      (sameCard ? sim?.phone_number.trim() : '') || ''
    const local = device?.private_ip?.trim() || device?.private_ipv6?.trim() || ''
    const ip = admin && !changed ? (remote ? route?.ip || '' : local) : ''
    return { line, number, ip, usb: Boolean(ip && route?.usb), changed, vitals: changed ? undefined : route?.vitals }
  })
}
