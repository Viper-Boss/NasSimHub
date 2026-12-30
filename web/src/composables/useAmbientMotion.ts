import { computed, onBeforeUnmount, onMounted, ref, type Ref } from 'vue'
import { reduceMotion } from '../state/appearance'

// Only ambient decoration pauses. Timers, navigation, call controls and data polling still work.
export function useAmbientMotion(canvas: Ref<HTMLCanvasElement | null>) {
  const media = window.matchMedia?.('(prefers-reduced-motion: reduce)')
  const still = ref(!!media?.matches)
  const hidden = ref(document.hidden)
  const offscreen = ref(false)
  let observer: IntersectionObserver | undefined
  const refresh = () => {
    hidden.value = document.hidden
    still.value = !!media?.matches
  }
  onMounted(() => {
    media?.addEventListener('change', refresh)
    document.addEventListener('visibilitychange', refresh)
    if (canvas.value && typeof IntersectionObserver === 'function') {
      observer = new IntersectionObserver(entries => { offscreen.value = !entries[0]?.isIntersecting })
      observer.observe(canvas.value)
    }
  })
  onBeforeUnmount(() => {
    media?.removeEventListener('change', refresh)
    document.removeEventListener('visibilitychange', refresh)
    observer?.disconnect()
  })
  return computed(() => reduceMotion.value || still.value || hidden.value || offscreen.value)
}
