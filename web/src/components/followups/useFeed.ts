import { onScopeDispose, ref, shallowRef, watch } from 'vue'
import { callsResource, threadsResource } from '../../state/workspace'
import { changes, scope } from './api'
import { refreshDelay } from './model'

// Only a visible web client polls. A foreground return, an event and a
// server deadline share one timer and cannot start competing fetches.
export function useFeed<T extends { now_ms: number; next_ms: number }>(
  request: (signal: AbortSignal) => Promise<T>,
  interval: number,
  options: { history?: boolean; paused?: () => boolean } = {}
) {
  const data = shallowRef<T | null>(null)
  const loading = ref(false)
  const error = ref(false)
  let active: AbortController | undefined
  let timer: ReturnType<typeof setTimeout> | undefined
  let scheduledAt = Infinity
  let lastRead = -Infinity
  let disposed = false
  const enabled = () => !!scope.value && !disposed && !document.hidden && !options.paused?.()
  function clearTimer() {
    clearTimeout(timer)
    scheduledAt = Infinity
  }
  function cancel() {
    clearTimer()
    active?.abort()
    active = undefined
    loading.value = false
  }
  function clear() {
    cancel()
    error.value = false
    data.value = null
    lastRead = -Infinity
  }
  function schedule(wait: number) {
    const at = performance.now() + wait
    if (!enabled() || at >= scheduledAt) return
    clearTimer()
    scheduledAt = at
    timer = setTimeout(() => { void reload() }, wait)
  }
  async function reload() {
    cancel()
    if (!enabled()) return
    const controller = new AbortController()
    active = controller
    loading.value = true
    error.value = false
    try {
      const result = await request(controller.signal)
      if (controller !== active) return
      data.value = result
      lastRead = performance.now()
      schedule(refreshDelay(result.next_ms, result.now_ms, interval))
    } catch {
      if (controller !== active) return
      error.value = true
      data.value = null
      schedule(Math.min(interval, 45_000))
    } finally {
      if (controller === active) {
        active = undefined
        loading.value = false
      }
    }
  }
  function now() {
    return data.value ? Math.floor(data.value.now_ms + performance.now() - lastRead) : Date.now()
  }
  function wake() {
    if (!enabled()) cancel()
    else if (!active) schedule(120)
  }
  watch(scope, () => { clear(); void reload() }, { immediate: true, flush: 'sync' })
  watch(changes, () => schedule(80))
  if (options.paused) watch(options.paused, paused => {
    if (paused) cancel()
    else void reload()
  }, { flush: 'sync' })
  if (options.history) {
    watch([() => callsResource.data, () => threadsResource.data], () => {
      if (!active) schedule(Math.max(500, lastRead + 5000 - performance.now()))
    })
  }
  document.addEventListener('visibilitychange', wake)
  window.addEventListener('online', wake)
  window.addEventListener('focus', wake)
  onScopeDispose(() => {
    disposed = true
    cancel()
    document.removeEventListener('visibilitychange', wake)
    window.removeEventListener('online', wake)
    window.removeEventListener('focus', wake)
  })
  return { data, error, loading, reload, clear, now }
}
