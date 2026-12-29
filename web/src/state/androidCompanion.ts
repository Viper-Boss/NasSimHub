// Only the pinned top-level WebView receives this transferred port. Keep the
// NAS event ID, number, caller, message, and all credentials inside the page.
type Alert = { tag: string; onClick: () => void; onCallAction?: (action: 'answer' | 'reject') => void }
let port: MessagePort | undefined
let enabled = false
let pending: Alert[] = []
const callbacks = new Map<string, Alert>()
let initialized = false

function nativeClient(): boolean {
  return typeof window !== 'undefined' && window.isSecureContext && window.top === window &&
    / NasSimHubAndroid\/1$/.test(window.navigator.userAgent)
}

function connect(event: MessageEvent): void {
  if (event.data !== 'nassimhub.android/1' || event.source || event.ports.length !== 1) return
  port?.close()
  callbacks.clear()
  enabled = false
  port = event.ports[0]!
  port.onmessage = ({ data }) => {
    if (data === 'enabled' || data === 'disabled') {
      enabled = data === 'enabled'
      for (const alert of pending.splice(0)) sendAndroidNotification(alert)
      if (!enabled) callbacks.clear()
      return
    }
    if (data === 'online') {
      window.dispatchEvent(new Event('online'))
      return
    }
    if (typeof data !== 'string') return
    const [verb, nonce] = data.split(':')
    if (!nonce) return
    const alert = callbacks.get(nonce)
    if (!alert) return
    callbacks.delete(nonce)
    if (verb === 'open') alert.onClick()
    else if (verb === 'answer' || verb === 'reject') alert.onCallAction?.(verb)
  }
  port.postMessage('ready')
}

export function initializeAndroidCompanion(): void {
  if (initialized || !nativeClient()) return
  initialized = true
  window.addEventListener('message', connect)
}

export function shutdownAndroidCompanion(): void {
  if (!initialized) return
  initialized = false
  window.removeEventListener('message', connect)
  port?.postMessage('detached')
  port?.close()
  port = undefined
  enabled = false
  callbacks.clear()
  pending = []
}

export function sendAndroidNotification(alert: Alert): boolean {
  if (!initialized || document.documentElement.classList.contains('hub-private')) return false
  try {
    if (window.localStorage.getItem('nassimhub.push')) return false
  } catch { return false }
  const kind = alert.tag.startsWith('modemdeck-call-') ? 'call'
    : alert.tag.startsWith('modemdeck-sms-') ? 'sms' : alert.tag === 'fleet-alert' ? 'fleet' : ''
  if (!kind) return false
  if (!port) {
    pending = [...pending.slice(-15), alert]
    return true
  }
  if (!enabled) return false
  if ([...callbacks.values()].some(item => item.tag === alert.tag) && kind !== 'fleet') return true
  const nonce = Array.from(crypto.getRandomValues(new Uint32Array(4)), n => n.toString(16).padStart(8, '0')).join('')
  if (callbacks.size >= 128) callbacks.delete(callbacks.keys().next().value!)
  callbacks.set(nonce, alert)
  port.postMessage(kind + ':' + nonce)
  return true
}

export function clearEndedAndroidCalls(ringing: string[]): void {
  const ended = (alert: Alert) => alert.tag.startsWith('modemdeck-call-') &&
    !ringing.includes(alert.tag.slice('modemdeck-call-'.length))
  pending = pending.filter(alert => !ended(alert))
  for (const [nonce, alert] of callbacks) {
    if (!ended(alert)) continue
    callbacks.delete(nonce)
    port?.postMessage('end:' + nonce)
  }
}
