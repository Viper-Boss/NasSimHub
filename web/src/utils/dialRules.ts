import { formatPhoneNumber } from './format'

export type PrefixRule = { prefix: string; line_id: string }
export type RuleBook = { revision: number; prefixes: PrefixRule[]; contacts: Record<string, string> }

export function validDialPrefix(value: string) {
  return /^(?:\+[1-9]\d{0,14}|\d{1,15})$/.test(value)
}

// Only apply a local prefix to the digits as dialled. A + prefix matches
// the international form, including a local number in the home region.
// Resolve the longest prefix in each namespace before comparing preferences.
export function chooseRule(book: RuleBook, number: string, region: string, preferred = '') {
  const raw = number.trim().replace(/[\s().\-/]/g, '')
  if (!validDialPrefix(raw)) return { id: '', conflict: false, match: '' }
  const full = raw.startsWith('+') ? raw :
    formatPhoneNumber(raw, region, true).replace(/[\s().\-/]/g, '')
  const known = book.contacts[full]
  const contact = preferred || known || ''
  const matches = book.prefixes.filter(rule => rule.prefix.startsWith('+')
    ? full.startsWith(rule.prefix) : raw.startsWith(rule.prefix))
  const local = matches.filter(r => !r.prefix.startsWith('+'))
  const intl = matches.filter(r => r.prefix.startsWith('+'))
  const longest = (group: PrefixRule[]) => group.filter(r =>
    !group.some(other => other.prefix.length > r.prefix.length))
  const best = [...longest(local), ...longest(intl)]
  const ids = new Set(best.map(r => r.line_id))
  if (preferred) ids.add(preferred)
  if (known !== undefined) ids.add(known)
  return {
    id: contact || best[0]?.line_id || '',
    conflict: ids.size > 1 || ids.has(''),
    match: contact ? 'contact' : best[0]?.prefix || ''
  }
}
