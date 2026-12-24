import type { Device, DeviceHardwareConfiguration, LineSummary } from '../api/types'
import { isRegisteredNetwork } from './operatorNetwork'

// last_seen is the device snapshot, not a dedicated RF probe. The node
// supplies a separate clock for IMS. Do not extend either on browser reload.
const snapshotTTL = 2 * 60_000
const imsTTL = 24 * 60 * 60_000

function clock(stamp: string | undefined, now: number, ttl: number) {
  const ms = Date.parse(stamp ?? '')
  if (!Number.isFinite(ms) || ms <= 0) return { at: null, status: 'missing' as const }
  if (ms > now) return { at: null, status: 'future' as const }
  return { at: ms, status: now - ms > ttl ? 'stale' as const : 'recent' as const }
}

function percent(n: number | null | undefined) {
  return n != null && Number.isFinite(n) && n >= 0 && n <= 100 ? n : undefined
}

export function radioEvidence(line: LineSummary | undefined, device: Device | undefined,
  hardware: DeviceHardwareConfiguration | undefined, now: number, interrupted: boolean) {
  const match = !!line?.id && line.id === hardware?.line_id
  const sameDevice = !!line?.device_imei && line.device_imei === device?.imei
  const wrongCard = !!(sameDevice && line?.iccid && device?.current_iccid && line.iccid !== device.current_iccid)
  const coherent = match && !wrongCard
  const node = hardware?.capabilities.radio.backend === 'nassimhub-node'
  const check = coherent && node ? hardware?.node_voice : undefined
  const imsTime = clock(check?.checked_at, now, imsTTL)
  const sample = coherent && sameDevice ? device : undefined
  const seen = clock(sample?.last_seen, now, snapshotTTL)
  const registration = line?.registration_state_known ? line.registration_state : line?.state
  const reading = coherent ? percent(line?.signal_quality) ?? percent(sample?.signal_quality) : undefined
  const state = !coherent ? 'mismatch'
    : interrupted || sample?.present === false ? 'interrupted'
    : seen.status === 'future' ? 'clock'
    : seen.status === 'stale' ? 'stale'
    : hardware?.flight_mode_known && hardware.flight_mode ? 'flight'
    : hardware?.radio.enabled_known && !hardware.radio.enabled ? 'radioOff'
    : line?.emergency_only ? 'emergency'
    : registration === 'denied' ? 'denied'
    : registration === 'searching' ? 'searching'
    : ['unregistered', 'idle', 'no-service'].includes(registration ?? '') ? 'noService'
    : reading === undefined ? 'missing'
    : !seen.at ? 'undated'
    : isRegisteredNetwork(line) ? 'registered' : 'unconfirmed'
  const show = ['registered','undated','unconfirmed','missing'].includes(state)
  const ims = imsTime.status === 'recent' ? check : undefined
  const imsState = !coherent ? 'mismatch'
    : imsTime.status === 'future' ? 'clock'
    : imsTime.status === 'stale' ? 'imsStale'
    : ims?.result ?? 'unknown'
  return {
    state, signal: show ? reading : undefined, device: show ? sample : undefined,
    snapshotAt: seen.at, previous: seen.status === 'stale' || state === 'interrupted' ? percent(sample?.signal_quality) : undefined,
    ims, imsState, imsAt: imsTime.at
  } as const
}
