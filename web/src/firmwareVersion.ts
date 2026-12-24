// Display only. Never send these labels back as a signed tag or an epoch.
export function stickVersion(epoch: number | null | undefined): string {
  return typeof epoch === 'number' && Number.isSafeInteger(epoch) && epoch > 0
    ? '1.' + epoch
    : '—'
}

// Older native workers and image publishing require SemVer tags. The new
// release line reserves patch zero. Never collapse two different old patches.
export function hubVersion(raw: string | null | undefined): string {
  const value = raw?.trim() ?? ''
  const match = /^v?([1-9]\d*)\.(0|[1-9]\d*)(?:\.0)?(?:-(rc|beta)\.([1-9]\d*))?$/.exec(value)
  if (!match) return value
  const number = match[1] + '.' + match[2]
  return match[3] ? number + ' (' + match[3].toUpperCase() + ' ' + match[4] + ')' : number
}

export function packageLabel(name: string, tag: string): string {
  const match = /^rustsimhub-(ufi003-v02|ufi001c)-([1-9]\d{0,14})\.rshapp$/.exec(name)
  return match ? match[1] + ' · ' + stickVersion(Number(match[2])) : tag + ' · ' + name
}
