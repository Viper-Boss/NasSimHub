// Load the native notification channel only inside our Android WebView.
// Retain event order across the dynamic import and discard stale sessions.
type Companion = typeof import('./androidCompanion')
let loading: Promise<Companion> | undefined
let active: Companion | undefined

export function initializeAndroidCompanion() {
  if (loading || !/ NasSimHubAndroid\/1$/.test(navigator.userAgent) ||
      !window.isSecureContext || window.top !== window) return
  const request = loading = import('./androidCompanion')
  void request.then(module => {
    if (loading !== request) return
    active = module
    module.initializeAndroidCompanion()
  }, () => { if (loading === request) loading = undefined })
}

export function shutdownAndroidCompanion() {
  loading = undefined
  active?.shutdownAndroidCompanion()
  active = undefined
}

function queued(work: (module: Companion) => void) {
  const request = loading
  if (!request) return false
  void request.then(module => { if (request === loading) work(module) }, () => {})
  return true
}

export function sendAndroidNotification(alert: Parameters<Companion['sendAndroidNotification']>[0]) {
  return active ? active.sendAndroidNotification(alert) : queued(module => module.sendAndroidNotification(alert))
}

export function clearEndedAndroidCalls(ids: string[]) {
  if (active) active.clearEndedAndroidCalls(ids)
  else queued(module => module.clearEndedAndroidCalls(ids))
}
