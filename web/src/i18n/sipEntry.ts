// Shared navigation copy. Load the full SIP vocabulary with the settings page.
export const sipEntry = { 'SIP phones': 'SIP 家庭电话' }

export function sipEntryLabel(locale: string) {
  return locale.startsWith('zh') ? sipEntry['SIP phones'] : 'SIP phones'
}
