import { readFileSync } from 'node:fs'
import { afterEach, expect, it, vi } from 'vitest'
import { trackHandheld } from '../src/composables/handheld'

const root = document.documentElement
let dispose: (() => void) | undefined
afterEach(() => {
  dispose?.()
  dispose = undefined
  document.body.replaceChildren()
  localStorage.clear()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

it('keeps all custom accent controls readable with their light and dark foregrounds', () => {
  function luminance(hex: string) {
    const values = hex.slice(1).match(/../g)!.map(pair => parseInt(pair, 16) / 255)
      .map(c => c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4)
    return values[0] * 0.2126 + values[1] * 0.7152 + values[2] * 0.0722
  }
  const colors = readFileSync('src/styles/display.css', 'utf8')
  const palette = [...colors.matchAll(/--chosen-light:\s*(#[a-f0-9]{6});\s*--chosen-dark:\s*(#[a-f0-9]{6});/g)]
  expect(palette).toHaveLength(4)
  for (const [, light, dark] of palette) {
    expect(1.05 / (luminance(light) + 0.05)).toBeGreaterThanOrEqual(4.5)
    expect((luminance(dark) + 0.05) / (luminance('#090e18') + 0.05)).toBeGreaterThanOrEqual(4.5)
  }
})

it('follows OS changes only in automatic mode, persists OLED, accent and reduced motion', async () => {
  const themeColor = document.createElement('meta')
  themeColor.name = 'theme-color'
  document.head.append(themeColor)
  const media = window.matchMedia('(prefers-color-scheme: dark)')
  const dark = vi.spyOn(media, 'matches', 'get').mockReturnValue(true)
  vi.spyOn(window, 'matchMedia').mockReturnValue(media)
  const state = await import('../src/state/appearance')
  await state.initializeAppearance()
  state.setMode('system')
  expect(root.dataset.theme).toBe('dark')
  dark.mockReturnValue(false)
  media.dispatchEvent(new Event('change'))
  expect(root.dataset.theme).toBe('light')
  state.setMode('oled')
  state.setAccent('violet')
  state.setReduceMotion(true)
  media.dispatchEvent(new Event('change'))
  expect(root.dataset.theme).toBe('dark')
  expect(root.dataset.oled).toBe('true')
  expect(themeColor.content).toBe('#000000')
  themeColor.remove()
  state.displayMode.value = 'light'
  state.accent.value = 'default'
  state.reduceMotion.value = false
  await state.initializeAppearance()
  expect(state.displayMode.value).toBe('oled')
  expect(root.dataset.motion).toBe('reduce')
  expect(root.dataset.accent).toBe('violet')
  state.toggleAppearance()
  expect(root.dataset.oled).toBeUndefined()
  expect(root.dataset.theme).toBe('light')
  localStorage.setItem('homesim.accent', 'invalid')
  await state.initializeAppearance()
  expect(root.dataset.accent).toBeUndefined()
})

it('only navigates back from a deliberate inset swipe in the same detail view', () => {
  const back = vi.fn()
  let key = '/settings/preferences'
  dispose = trackHandheld(() => key, back)
  document.body.innerHTML = '<main class="workspace-route-content"><section></section><button></button><div class="swipe-action-row"></div></main>'
  function touch(target: string, phase: string, x: number, y: number) {
    const value = { clientX: x, clientY: y }
    const event = Object.assign(new Event('touch' + phase, { bubbles: true }), {
      touches: phase === 'end' ? [] : [value], changedTouches: [value]
    })
    document.querySelector(target)!.dispatchEvent(event)
  }
  for (const target of ['button', '.swipe-action-row']) {
    touch(target, 'start', 28, 40)
    touch(target, 'end', 150, 41)
  }
  touch('section', 'start', 4, 40)
  touch('section', 'end', 150, 41)
  touch('section', 'start', 28, 40)
  touch('section', 'move', 54, 120)
  touch('section', 'end', 150, 40)
  touch('section', 'start', 28, 40)
  key = '/settings/security'
  touch('section', 'end', 150, 41)
  expect(back).not.toHaveBeenCalled()
  touch('section', 'start', 28, 40)
  touch('section', 'end', 150, 41)
  expect(back).toHaveBeenCalledTimes(1)
  dispose()
  touch('section', 'start', 28, 40)
  touch('section', 'end', 150, 41)
  expect(back).toHaveBeenCalledTimes(1)
})

it('shrinks for an overlay keyboard, ignores pinch zoom and restores on blur', () => {
  vi.useFakeTimers()
  const viewport = Object.assign(new EventTarget(), { scale: 1, height: 310, offsetTop: 13 })
  vi.stubGlobal('visualViewport', viewport)
  vi.stubGlobal('innerHeight', 700)
  const field = document.createElement('textarea')
  document.body.append(field)
  dispose = trackHandheld(() => '', () => {})
  field.focus()
  vi.advanceTimersByTime(30)
  expect(root.dataset.keyboard).toBe('true')
  expect(root.style.getPropertyValue('--visible-height')).toBe('310px')
  viewport.scale = 1.3
  viewport.dispatchEvent(new Event('resize'))
  vi.advanceTimersByTime(30)
  expect(root.dataset.keyboard).toBeUndefined()
  viewport.scale = 1
  viewport.dispatchEvent(new Event('resize'))
  vi.advanceTimersByTime(30)
  field.blur()
  vi.advanceTimersByTime(30)
  expect(root.style.getPropertyValue('--visible-height')).toBe('')
})
