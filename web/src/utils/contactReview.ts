import type { Contact, ContactPhone, Page } from '../api/types'
import { formatPhoneNumber, phoneDestination } from './format'
import { cnCarrierOf, cnRegionOf } from './phoneRegion'

// Do not turn the first visible page into an incomplete backup or merge list.
export async function contactPages(list: (cursor: string) => Promise<Page<Contact>>) {
  const result = new Map<string, Contact>()
  const cursors = new Set<string>()
  let cursor = ''
  do {
    const page = await list(cursor)
    for (const contact of page.items) {
      if (result.has(contact.id)) throw new Error('Contact page changed')
      result.set(contact.id, contact)
    }
    if (!page.meta.has_more) break
    cursor = page.meta.next_cursor
    if (!cursor || cursors.has(cursor)) throw new Error('Invalid contact cursor')
    cursors.add(cursor)
  } while (cursor)
  return [...result.values()]
}

export function displayContactPhone(phone: ContactPhone) {
  return formatPhoneNumber(phoneDestination(phone), phone.region, true)
}

export function contactPrimaryLabel(phones: ContactPhone[]) {
  const main = phones.find(phone => phone.primary) || phones[0]
  if (!main) return ''
  const number = displayContactPhone(main)
  const region = number.startsWith('+86') ? cnRegionOf(number) : ''
  return region ? number + ' · ' + region : number
}

export function contactArea(phone: ContactPhone, locale: string) {
  const number = phoneDestination(phone)
  if (/^\+86/.test(number)) {
    const facts = [cnRegionOf(number),cnCarrierOf(number)].filter(Boolean).join(' · ')
    if (facts) return facts
  }
  if (!phone.region || !/^[A-Z]{2}$/.test(phone.region)) return ''
  try { return new Intl.DisplayNames(locale, { type: 'region' }).of(phone.region) || phone.region }
  catch { return phone.region }
}

export function duplicateGroups(contacts: Contact[]) {
  const groups = new Map<string, Contact[]>()
  for (const row of contacts) {
    const name = row.display_name.normalize('NFKC').toLocaleLowerCase().replace(/\s+/g, '')
    const pins = new Set(name ? ['name:' + name] : [])
    for (const phone of row.phones) {
      const normalized = displayContactPhone(phone).replace(/[().\s\-/]/g, '')
      if (/^\+\d{7,15}$/.test(normalized)) pins.add('tel:' + normalized)
    }
    for (const pin of pins) {
      if (!pin) continue
      const list = groups.get(pin) || []
      list.push(row)
      groups.set(pin, list)
    }
  }
  return [...groups.values()].filter(group => group.length > 1)
}

export function previewMerge(keep: Contact, other: Contact) {
  const notes = [...new Set([keep.notes, other.notes].map(n => n?.trim()).filter(Boolean))].join('\n')
  const known = new Set(keep.phones.map(phone => phone.normalized_number).filter(Boolean))
  const extras = other.phones.filter(phone => !phone.normalized_number || !known.has(phone.normalized_number))
  const phones = [...keep.phones,...extras]
  const line = keep.preferred_line_id || other.preferred_line_id || ''
  return {
    phones, notes, line, favorite: keep.favorite || other.favorite,
    duplicatePhone: extras.length < other.phones.length,
    lineConflict: Boolean(keep.preferred_line_id && other.preferred_line_id && keep.preferred_line_id !== other.preferred_line_id),
    avatarConflict: Boolean(keep.avatar && other.avatar && keep.avatar !== other.avatar),
    invalid: keep.id === other.id || phones.length > 50 || Array.from(notes).length > 4000
  }
}
