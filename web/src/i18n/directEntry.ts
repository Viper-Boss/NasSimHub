// Kept apart from the page's own copy: the navigation is in the startup bundle.
export const directTitle = (locale: string) => locale.startsWith('zh') ? 'NAS 直连' : 'NAS direct link'
export const directSubtitle = (locale: string) =>
  locale.startsWith('zh') ? '和另一台 NAS 加密互传短信和未接来电' : 'Exchange messages and missed calls with another NAS'
