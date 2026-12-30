import { onBeforeUnmount, onMounted } from 'vue'

// Keep the gesture and mobile viewport code outside the desktop startup bundle.
export function useHandheld(detail: () => string, back: () => void) {
  const narrow = window.matchMedia('(max-width: 860px)')
  let dispose: (() => void) | undefined
  let generation = 0
  function reset() {
    generation++
    dispose?.()
    dispose = undefined
  }
  async function sync() {
    reset()
    if (!narrow.matches) return
    const current = generation
    try {
      const { trackHandheld } = await import('./handheld')
      if (current === generation) dispose = trackHandheld(detail, back)
    } catch { /* Navigation remains usable with the standard header actions offline. */ }
  }
  onMounted(() => {
    narrow.addEventListener('change', sync)
    void sync()
  })
  onBeforeUnmount(() => {
    narrow.removeEventListener('change', sync)
    reset()
  })
}
