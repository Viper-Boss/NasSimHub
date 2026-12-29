import '../styles/handheld.css'

const editable = 'textarea,input:not([type=checkbox]):not([type=range]):not([type=radio]),[contenteditable=true]'
const modal = '[aria-modal=true],.drawer-backdrop,.overlay-backdrop'
const interactive = 'a,button,input,select,textarea,[role=button],[contenteditable=true],.swipe-action-row,.workspace-section-nav,.mobile-nav'

export function trackHandheld(detail: () => string, back: () => void) {
  const root = document.documentElement
  const viewport = window.visualViewport
  let frame = 0
  let start: { x: number; y: number; key: string; time: number } | undefined
  function clear() {
    delete root.dataset.keyboard
    root.style.removeProperty('--visible-height')
    root.style.removeProperty('--visible-offset')
  }
  function resize() {
    cancelAnimationFrame(frame)
    frame = requestAnimationFrame(() => {
      const field = document.activeElement
      // Only compensate for keyboards that overlay the layout viewport. Browser zoom
      // also shrinks the visual viewport and must keep its own scrolling behaviour.
      if (!viewport || viewport.scale !== 1 || window.innerHeight - viewport.height < 96 || !field?.matches(editable)) {
        clear()
        return
      }
      root.dataset.keyboard = 'true'
      root.style.setProperty('--visible-height', viewport.height + 'px')
      root.style.setProperty('--visible-offset', viewport.offsetTop + 'px')
      if (field.getBoundingClientRect().bottom > viewport.offsetTop + viewport.height) {
        field.scrollIntoView({ block: 'nearest', inline: 'nearest', behavior: 'instant' })
      }
    })
  }
  function cancel() { start = undefined }
  function begin(event: TouchEvent) {
    cancel()
    const touch = event.touches[0]
    const key = detail()
    const target = event.target
    // Leave the native browser edge gesture untouched. Don't steal row actions,
    // text selection, timelines, a drag in a horizontally scrollable panel or multi-touch.
    if (!touch || !key || event.touches.length !== 1 || touch.clientX < 20 || touch.clientX > 54 ||
        !(target instanceof Element) || !target.closest('.workspace-route-content') ||
        target.closest(interactive) || document.querySelector(modal) || root.dataset.keyboard) return
    for (let el: Element | null = target; el; el = el.parentElement) {
      if (el.scrollWidth > el.clientWidth && /auto|scroll/.test(getComputedStyle(el).overflowX)) return
    }
    start = { x: touch.clientX, y: touch.clientY, key, time: event.timeStamp }
  }
  function move(event: TouchEvent) {
    const touch = event.touches[0]
    if (start && (!touch || event.touches.length !== 1 || Math.abs(touch.clientY - start.y) > 38 || touch.clientX < start.x - 8)) cancel()
  }
  function end(event: TouchEvent) {
    const origin = start
    cancel()
    const touch = event.changedTouches[0]
    if (!origin || !touch || event.touches.length || event.defaultPrevented || origin.key !== detail() ||
        event.timeStamp - origin.time > 650 || document.querySelector(modal) || window.getSelection()?.toString()) return
    const distance = touch.clientX - origin.x
    if (distance >= 78 && distance > 2.5 * Math.abs(touch.clientY - origin.y)) back()
  }
  const events = new AbortController()
  const options = { passive: true, signal: events.signal }
  document.addEventListener('touchstart', begin, options)
  document.addEventListener('touchmove', move, options)
  document.addEventListener('touchend', end, options)
  document.addEventListener('touchcancel', cancel, options)
  document.addEventListener('focusin', resize, options)
  document.addEventListener('focusout', resize, options)
  viewport?.addEventListener('resize', resize, options)
  viewport?.addEventListener('scroll', resize, options)
  window.addEventListener('resize', resize, options)
  root.dataset.handheld = 'true'
  resize()
  return () => {
    events.abort()
    cancelAnimationFrame(frame)
    delete root.dataset.handheld
    clear()
  }
}
