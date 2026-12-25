export const skins = ['classic', 'cards', 'night', 'signal'] as const
export type Skin = (typeof skins)[number]
export type Appearance = 'dark' | 'light'
/** The mode a skin was drawn for, and the browser bar colour in each mode. */
export type Look = { mode: Appearance } & Record<Appearance, string>

const optional: Record<Exclude<Skin, 'classic'>, Look & { sheet: () => Promise<unknown> }> = {
  cards: { mode: 'light', dark: '#101217', light: '#ffffff', sheet: () => import('./cards.css') },
  night: { mode: 'dark', dark: '#050d1f', light: '#f3f7fe', sheet: () => import('./night.css') },
  signal: { mode: 'light', dark: '#ffd60a', light: '#ffd60a', sheet: () => import('./signal.css') }
}

/**
 * Downloads one skin; rejects when it cannot, or when there is no such skin.
 * The shared sheet always goes first: a skin's own rules are as specific as the
 * ones they replace, so they have to follow them in the document.
 */
export async function loadSkin(id: Exclude<Skin, 'classic'>): Promise<Look> {
  if (!Object.hasOwn(optional, id)) throw new Error('Unknown skin')
  await import('./shared.css')
  await optional[id].sheet()
  return optional[id]
}
