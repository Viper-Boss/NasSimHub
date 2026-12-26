import { ref } from 'vue'
import type { Appearance, Look, Skin } from '../styles/skins/load'

export type { Appearance, Skin }

// Appearance only. Never store account credentials or communication data here.
// This file is part of the startup shell: anything only an optional skin needs
// belongs in styles/skins/load.ts, which is downloaded with the skin.
const modeKey = 'homesim.appearance'
const skinKey = 'homesim.skin'

const classic: Look = { mode: 'dark', dark: '#090f1c', light: '#f0f5fc' }
let look = classic
let request = 0

export const appearance = ref<Appearance>('dark')
export const skin = ref<Skin>('classic')

function read(key: string): string | null {
  try { return localStorage.getItem(key) } catch { return null }
}
function write(key: string, value: string): void {
  try { localStorage.setItem(key, value) } catch { /* Keep the current session usable. */ }
}
// Each skin remembers light or dark on its own.
const skinModeKey = () => skin.value === 'classic' ? modeKey : modeKey + '.' + skin.value

function applyAppearance(): void {
  const { dataset } = document.documentElement
  dataset.theme = appearance.value
  if (skin.value === 'classic') delete dataset.skin
  else dataset.skin = skin.value
  document.querySelector('meta[name="theme-color"]')?.setAttribute('content', look[appearance.value])
}

function show(id: Skin, next: Look): void {
  skin.value = id
  look = next
  const saved = read(skinModeKey())
  appearance.value = saved === 'light' || saved === 'dark' ? saved : look.mode
  applyAppearance()
}

/** Applies a skin once its styles are here. Resolves false when they cannot load. */
export async function setSkin(id: Skin): Promise<boolean> {
  const current = ++request
  try {
    const next = id === 'classic' ? classic : await (await import('../styles/skins/load')).loadSkin(id)
    // A later choice made while this one was loading wins.
    if (current === request) {
      show(id, next)
      write(skinKey, id)
    }
    return true
  } catch { return false }
}

/** Settles once the saved skin is on screen; never rejects. */
export async function initializeAppearance(): Promise<void> {
  show('classic', classic)
  const saved = read(skinKey)
  if (saved && saved !== 'classic') {
    // A stalled optional stylesheet must not block login or the dialler.
    let timer: ReturnType<typeof setTimeout> | undefined
    try {
      await Promise.race([setSkin(saved as Skin), new Promise<void>(resolve => {
        timer = setTimeout(resolve, 2500)
      })])
    } finally { clearTimeout(timer) }
  }
}

export function toggleAppearance(): void {
  appearance.value = appearance.value === 'dark' ? 'light' : 'dark'
  applyAppearance()
  write(skinModeKey(), appearance.value)
}
