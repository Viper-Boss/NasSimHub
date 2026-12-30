import { readonly, ref, shallowRef } from 'vue'

type InstallPrompt = Event & {
  prompt: () => Promise<void>
  userChoice: Promise<{ outcome: 'accepted' | 'dismissed' }>
}
const prompt = shallowRef<InstallPrompt | null>(null)
const installed = ref(false)
const accepted = ref(false)
const failed = ref(false)
const busy = ref(false)
const workerFailed = ref(false)
export const companion = readonly({ prompt, installed, accepted, failed, busy, workerFailed })

let listening = false
let workerRequested = false

export function initializeCompanion() {
  if (listening || typeof window === 'undefined') return
  listening = true
  const display = window.matchMedia?.('(display-mode: standalone)')
  function checkDisplay() {
    installed.value = Boolean(display?.matches || (navigator as Navigator & { standalone?: boolean }).standalone)
    if (installed.value) void registerOfflineNotice()
  }
  checkDisplay()
  display?.addEventListener?.('change', checkDisplay)
  window.addEventListener('beforeinstallprompt', event => {
    if (typeof (event as InstallPrompt).prompt !== 'function') return
    event.preventDefault()
    prompt.value = event as InstallPrompt
    accepted.value = false
    installed.value = false
    failed.value = false
  })
  window.addEventListener('appinstalled', () => {
    accepted.value = false
    prompt.value = null
    installed.value = true
    failed.value = false
    void registerOfflineNotice()
  })
}

// A worker is only useful to people setting up or launching the mobile app.
// A manually accepted NAS certificate can still fail the browser's worker check.
export async function registerOfflineNotice() {
  if (workerRequested || !import.meta.env.PROD || typeof window === 'undefined' || !window.isSecureContext || !navigator.serviceWorker) return
  workerRequested = true
  workerFailed.value = false
  try {
    await navigator.serviceWorker.register('/nassimhub-sw.js', { scope: '/', updateViaCache: 'none' })
  } catch {
    workerFailed.value = true
    workerRequested = false
  }
}

export async function installCompanion() {
  const choice = prompt.value
  if (!choice || busy.value || installed.value) return
  busy.value = true
  failed.value = false
  prompt.value = null
  try {
    await choice.prompt()
    const { outcome } = await choice.userChoice
    // A user's acceptance does not prove installation has completed.
    accepted.value = outcome === 'accepted' && !installed.value
    if (accepted.value) void registerOfflineNotice()
  } catch {
    failed.value = true
  } finally {
    busy.value = false
  }
}
