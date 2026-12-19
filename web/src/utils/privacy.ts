export function maskIdentifier(value?: string): string {
  const normalized = value?.trim() || ''
  if (!normalized) return '—'
  if (Array.from(normalized).length <= 8) return '••••'
  return `••••${Array.from(normalized).slice(-4).join('')}`
}
