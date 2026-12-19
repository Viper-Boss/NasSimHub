import type { Device, LineSummary } from '../api/types'

type Route = { address?: string }
type Peer = {
  id: string
  line_epoch: number
  paths?: { wifi?: Route; usb?: Route }
}

export function readModuleRoutes(payload: unknown) {
  const peers = (payload as { devices?: Peer[] } | null)?.devices
  const routes = new Map<string, { iccid: string; ip: string; usb: boolean }>()
  if (!Array.isArray(peers)) return routes
  for (const peer of peers) {
    if (!peer?.id || !Number.isSafeInteger(peer.line_epoch)) continue
    const wifi = peer.paths?.wifi?.address?.trim()
    const usb = peer.paths?.usb?.address?.trim()
    // Keep only the display fields. Never retain certificate pins in view state.
    routes.set(peer.id, {
      iccid: 'rsh:' + peer.id + ':' + peer.line_epoch,
      ip: wifi || usb || '',
      usb: !wifi && Boolean(usb)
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
    return { line, number, ip, usb: Boolean(ip && route?.usb) }
  })
}
