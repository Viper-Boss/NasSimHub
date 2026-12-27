import { computed, ref, watch, type Ref } from 'vue'
import { fixtureMode, writeJSON } from '../api/client'
import { sessionState } from './session'
import { showBrowserNotification } from './browserNotifications'
import { stableAlerts } from './stableAlerts'
import { issues, fleetWord } from '../i18n/fleetHealth'

export function alertCodes(data: unknown) {
  const result: Record<string, number> = {}
  if (
    !data ||
    typeof data !== 'object' ||
    !('alerts' in data) ||
    !data.alerts ||
    typeof data.alerts !== 'object'
  )
    return result
  for (const [code, count] of Object.entries(data.alerts)) {
    if (
      Object.hasOwn(issues, code) &&
      typeof count === 'number' &&
      Number.isInteger(count) &&
      count > 0 &&
      count <= 16
    )
      result[code] = count
  }
  return result
}

// Poll the NAS cache, not individual modems. Session changes cancel stale
// requests and invalidate suppression timers and previous health observations.
export function useFleetAlerts(locale: Ref<string>, open: () => void) {
  const current = ref<Record<string, number>>({})
  const text = computed(() =>
    Object.entries(current.value)
      .map(([key, n]) => issues[key]?.[locale.value.startsWith('zh') ? 0 : 1] + ' × ' + n)
      .join(' · ')
  )
  watch(
    () => [sessionState.status, sessionState.role, sessionState.userID] as const,
    ([status, role, id], _, cleanup) => {
      current.value = {}
      if (fixtureMode || status !== 'authenticated' || role !== 'admin' || !id) return
      const ctrl = new AbortController()
      let active = false
      const update = stableAlerts()
      async function poll() {
        if (active || ctrl.signal.aborted) return
        active = true
        try {
          const result = await writeJSON(
            '/api/v1/nodes/rustsimhub-transport',
            'POST',
            { action: 'alert_counts' },
            200,
            ctrl.signal,
            12000
          )
          if (ctrl.signal.aborted) return
          if (
            !result ||
            typeof result !== 'object' ||
            !('alerts' in result) ||
            !result.alerts ||
            typeof result.alerts !== 'object' ||
            Array.isArray(result.alerts)
          )
            return
          // Older hosts and temporarily missing measurements cannot verify a recovery.
          const confirmed =
            'verified_clear' in result && Array.isArray(result.verified_clear)
              ? new Set<string>(result.verified_clear.filter((k) => typeof k === 'string'))
              : undefined
          const change = update(alertCodes(result), Date.now(), confirmed)
          current.value = change.active
          const recovered = change.cleared.filter((key) => confirmed?.has(key))
          if (change.raised.length || recovered.length) {
            const zh = locale.value.startsWith('zh')
            const body = [
              change.raised.length ? fleetWord(locale.value, 'deviceAlert') + text.value : '',
              ...recovered.map(
                (k) =>
                  (issues[k]?.[zh ? 0 : 1] ?? '') +
                  (change.active[k]
                    ? zh
                      ? ' · 数量减少'
                      : ' · fewer affected'
                    : zh
                      ? ' · 已恢复'
                      : ' · recovered')
              ),
            ]
              .filter(Boolean)
              .join('\n')
            showBrowserNotification({
              title: 'NasSimHub',
              tag: 'fleet-alert',
              body,
              onClick: () => {
                if (!ctrl.signal.aborted) {
                  window.focus()
                  open()
                }
              },
            })
          }
        } catch {
          /* Unavailable or older NAS: never convert transport errors into hardware alerts. */
        } finally {
          active = false
        }
      }
      const timer = setInterval(() => void poll(), 20000)
      cleanup(() => {
        clearInterval(timer)
        ctrl.abort()
      })
      void poll()
    },
    { immediate: true }
  )
  return text
}
