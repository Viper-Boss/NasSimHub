import { usageWord } from '../i18n/usageAndSpace'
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
  if (Math.abs(value) < 1024) return value + ' B'
  const unit = Math.abs(value) >= 1024 ** 3 ? 'GiB' : 'MiB'
  const amount = Math.abs(value) / (unit === 'GiB' ? 1024 ** 3 : 1024 ** 2)
  return (value < 0 ? '−' : '') + (amount < 0.1 ? '<0.1' : amount.toFixed(1)) + ' ' + unit
}

export type SpaceProbe = {
  id: string
  tag?: string
  target: { address: string; certificate: string; line_epoch: number; installed: number }
}

export function checkRetention(value: unknown, installed: number) {
  if (!value || typeof value !== 'object') return null
  const { available_bytes: free, protected_epochs: kept, reclaimable_bytes: reclaim } = value as Record<string, unknown>
  if (typeof free !== 'number' || !bytes(free) || !Array.isArray(kept) || kept.length > 3 || kept[0] !== installed ||
      !kept.every((v, i) => typeof v === 'number' && bytes(v) && v > 0 && (!i || v < kept[i - 1])) ||
      (reclaim != null && (typeof reclaim !== 'number' || !bytes(reclaim)))) return null
  return { free, kept: kept as number[], reclaim: reclaim ?? null }
}

export function checkSpace(value: unknown, size: number | null) {
  if (!value || typeof value !== 'object') return null
  const { package_bytes: pkg, available_bytes: free, upload_required: upload, trial_required: trial,
    reclaimable_bytes: reclaim, protected_epochs: kept } = value as Record<string, unknown>
  const valid = (v: unknown): v is number => typeof v === 'number' && bytes(v)
  if (!valid(pkg) || !pkg || (size !== null && pkg !== size) || !valid(free) || !valid(upload) || upload < pkg ||
      (trial != null && (!valid(trial) || trial < 2 * pkg)) || (reclaim != null && !valid(reclaim)) ||
      (kept != null && (!Array.isArray(kept) || kept.length > 3 || !kept.every(k => valid(k) && k > 0)))) return null
  const uploadGap = Math.max(0, upload - free)
  const trialGap = trial == null ? null : Math.max(0, trial - free)
  const blocked = uploadGap > 0 || (trialGap ?? 0) > (reclaim ?? 0)
  return { free, upload, trial: trial ?? null, reclaim: reclaim ?? null, kept: kept as number[] | undefined, uploadGap, trialGap, blocked }
}

export function spaceSummary(locale: string, plan: NonNullable<ReturnType<typeof checkSpace>>) {
  const word = (k: Parameters<typeof usageWord>[1]) => usageWord(locale, k)
  const parts: string[] = []
  if (plan.uploadGap) parts.push(word('uploadGap') + ' ' + formatSpace(plan.uploadGap, ''))
  if (plan.trialGap === null) parts.push(word('incomplete'))
  else if (plan.trialGap) parts.push(word('trialGap') + ' ' + formatSpace(plan.trialGap, ''))
  if (!plan.blocked && plan.trialGap) parts.push(word('conditional'))
  return parts.join(' · ') || word('sufficient')
}
