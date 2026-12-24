import type { PublishedUpdate } from './autoUpdate'

// Compare only well-formed native tags. Selection and install eligibility
// remain server decisions, independent of the displayed version labels.
function nativeOrder(tag: string) {
  const match = /^v?(0|[1-9]\d{0,6})\.(0|[1-9]\d{0,6})(?:\.(0|[1-9]\d{0,6}))?(?:-(beta|rc)\.([1-9]\d{0,5}))?$/.exec(tag)
  if (!match) return
  return [Number(match[1]), Number(match[2]), Number(match[3] || 0),
    match[4] === 'beta' ? 1 : match[4] === 'rc' ? 2 : 3, Number(match[5] || 0)]
}
export function compareVersions(installed: string | number, release?: PublishedUpdate): 'unchecked' | 'manual' | 'current' | 'ahead' | 'available' {
  if (!release) return 'unchecked'
  if (typeof installed === 'number') {
    const published = release.epoch ?? 0
    if (![installed, published].every(n => Number.isSafeInteger(n) && n > 0)) return 'manual'
    return installed === published ? 'current' : installed > published ? 'ahead' : 'available'
  }
  const local = nativeOrder(installed)
  const published = nativeOrder(release.tag)
  if (!local || !published) return 'manual'
  for (let i = 0; i < local.length; i++) {
    if (local[i] !== published[i]) return local[i]! > published[i]! ? 'ahead' : 'available'
  }
  return 'current'
}

export function publishedStick(releases: readonly PublishedUpdate[], board?: string) {
  if (board) return releases.find(row => row.kind === board && row.kind !== 'hub')
  // Without a verified board, only show a version common to BOTH variants.
  const a = releases.find(row => row.kind === 'ufi003-v02')
  const b = releases.find(row => row.kind === 'ufi001c')
  if (a && b && a.epoch && a.epoch === b.epoch && a.tag === b.tag) return a
}
