import type { LineSummary, NetworkUsage } from '../api/types'
import type { NetworkRate } from '../utils/networkRate'

export type Limits = { enabled: boolean; monthMiB: number; peakMbps: number }

export const defaults = (): Limits => ({ enabled: false, monthMiB: 1024, peakMbps: 10 })

export function alertScope(user: string | undefined, line: LineSummary): string {
  // A stable NAS line can survive a SIM replacement. Include the actual card
  // binding (the device/line epoch for RustSimHub), never an editable number.
  const card = line.iccid?.trim()
  if (!user?.trim() || line.module_only || !line.id?.trim() || !card) return ''
  if (!/^(?:[0-9]{10,22}[fF]?|rsh:[^:\s]+:[1-9][0-9]*)$/.test(card)) return ''
  return JSON.stringify([user.trim(), line.id.trim(), card])
}

export async function preferenceKey(scope: string) {
  if (!scope || !globalThis.crypto?.subtle) return ''
  const bytes = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(scope))
  return 'nsh.traffic.v1.' + Array.from(new Uint8Array(bytes), n => n.toString(16).padStart(2, '0')).join('')
}

function threshold(value: unknown): value is number {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0 && value <= 10000000
}

export function validLimits(value: Limits) {
  return typeof value?.enabled === 'boolean' && threshold(value.monthMiB) &&
    threshold(value.peakMbps) && (value.monthMiB > 0 || value.peakMbps > 0)
}

export function readLimits(key: string): Limits {
  const raw = localStorage.getItem(key)
  if (raw) {
    try {
      const value = JSON.parse(raw)
      if (validLimits(value)) {
        return { enabled: value.enabled, monthMiB: value.monthMiB, peakMbps: value.peakMbps }
      }
    } catch { /* Ignore invalid browser state. */ }
  }
  return defaults()
}

export function trafficWarnings(limits: Limits, id: string, month?: NetworkUsage, rate?: NetworkRate) {
  const total = month && month.scope_kind === 'line' && month.scope_id === id &&
    [month.rx_bytes, month.tx_bytes, month.rx_bytes + month.tx_bytes].every(n => Number.isSafeInteger(n) && n >= 0)
    ? month.rx_bytes + month.tx_bytes : null
  const speed = rate && [rate.rxBytesPerSecond, rate.txBytesPerSecond].every(n => Number.isFinite(n) && n >= 0)
    ? (rate.rxBytesPerSecond + rate.txBytesPerSecond) * 8 : null
  return {
    month: limits.enabled && limits.monthMiB > 0 &&
      (total === null ? null : total >= limits.monthMiB * 1024 ** 2),
    peak: limits.enabled && limits.peakMbps > 0 &&
      (speed === null ? null : speed >= limits.peakMbps * 1e6)
  }
}
