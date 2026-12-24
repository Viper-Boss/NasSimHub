import type { PublishedUpdate, UpdateStatus } from '../state/autoUpdate'

type Bytes = number | undefined | null
type Catalog = { items: readonly UpdateStatus['items'][number][]; checking: boolean; failed: boolean }
type Device = {
  online: boolean
  resources?: { app_storage_free_bytes?: Bytes; app_storage_total_bytes?: Bytes }
  diagnostics?: { alerts?: string[] }
}

function bytes(value: Bytes): value is number {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0
}

export function usableSpace(free: Bytes, total: Bytes): number | null {
  return bytes(free) && bytes(total) && total > 0 && free <= total ? free : null
}

// A common epoch across boards does not prove that their package sizes match.
// Do not borrow the size of a cached older package either.
export function packageSize(catalog: Catalog | null, kind?: string, release?: PublishedUpdate) {
  if (!catalog || catalog.failed || catalog.checking || !kind || !release?.tag || release.kind !== kind) return null
  if (kind !== 'hub' && (!bytes(release.epoch) || !release.epoch)) return null
  const matches = catalog.items.filter(item => item.kind === kind && item.tag === release.tag &&
    (kind === 'hub' || item.epoch === release.epoch))
  const size = matches[0]?.total
  return matches.length === 1 && bytes(size) && size > 0 ? size : null
}

export function stickSpace(device: Device, size: number | null) {
  const free = device.online
    ? usableSpace(device.resources?.app_storage_free_bytes, device.resources?.app_storage_total_bytes)
    : null
  const margin = free === null || size === null ? null : free - size
  // Matches internal/rustsimbt/diagnostics.go. No credit for unverified reclaim.
  const low = device.online && (device.diagnostics?.alerts?.includes('space') === true ||
    (free !== null && (margin ?? free) <= 32 * 1024 ** 2))
  return { free, size, margin, low }
}

export function formatSpace(value: number | null, unknown: string) {
  if (value === null) return unknown
  if (value === 0) return '0 B'
  const unit = Math.abs(value) >= 1024 ** 3 ? 'GiB' : 'MiB'
  const amount = Math.abs(value) / (unit === 'GiB' ? 1024 ** 3 : 1024 ** 2)
  return (value < 0 ? '−' : '') + (amount < 0.1 ? '<0.1' : amount.toFixed(1)) + ' ' + unit
}
