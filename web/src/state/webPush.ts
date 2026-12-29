import { reactive, readonly, watch, type WatchStopHandle } from 'vue'
import type { Router } from 'vue-router'
import { fixtureMode, get, writeJSON } from '../api/client'
import { ApiError } from '../api/types'
import { i18n } from '../i18n'
import { messageThreadRoute } from '../router/messageRoute'
import { setNotificationWorker } from './browserNotifications'
import { companion, registerOfflineNotice } from './companion'
import { hubLayout, localQuiet } from './hubLayout'
import { sessionState } from './session'
import { refreshThreads, threadsResource } from './workspace'

const path = '/api/v1/account/web-push'
// Read by resumeWebPush() before this module is loaded.
const storageKey = 'nassimhub.push'

export type WebPushProblem =
  | '' | 'insecure' | 'workerFailed' | 'homeScreen' | 'unsupported' | 'denied' | 'dismissed'
  | 'subscribeFailed' | 'unsupportedService' | 'failed'
export type WebPushResult = '' | 'accepted' | 'unreachable' | 'gone' | 'rejected' | 'tooSoon'

type Saved = { user: string; content: boolean }

const state = reactive({
  enabled: false,
  content: true,
  busy: '' as '' | 'enable' | 'disable' | 'test' | 'check' | 'repair' | 'content',
  health: '' as '' | 'ready' | 'off' | 'mismatch' | 'permission',
  problem: '' as WebPushProblem,
  result: '' as WebPushResult
})
export const webPushState = readonly(state)

// Authorization may change while the browser waits for user input or a
// worker. Never apply an old choice or open an old thread in a new account.
let revision = 0
function boundAccount() {
  const user = sessionState.userID
  const initial = revision
  return () => initial === revision && !!user && user === sessionState.userID && sessionState.status === 'authenticated'
}
watch(() => [sessionState.userID, sessionState.status], () => {
  revision++
  stopWebPush()
  Object.assign(state, { enabled: false, busy: '', result: '', problem: '', health: '' })
}, { flush: 'sync' })

class PushFailure extends Error {
  constructor(readonly problem: WebPushProblem) { super(problem) }
}

function saved(): Saved | undefined {
  try {
    const value = JSON.parse(localStorage.getItem(storageKey) || 'null') as Saved | null
    if (value && value.user === sessionState.userID) return value
  } catch { /* Damaged preference: treat it as off. */ }
  return undefined
}

function save(enabled: boolean) {
  state.enabled = enabled
  if (enabled) localStorage.setItem(storageKey, JSON.stringify({ user: sessionState.userID, content: state.content }))
  else localStorage.removeItem(storageKey)
}

/** Why this browser cannot subscribe, decided without asking for permission. */
export function webPushObstacle(): WebPushProblem {
  if (fixtureMode) return ''
  if (!window.isSecureContext) return 'insecure'
  if (!('serviceWorker' in navigator) || !('PushManager' in window) || !('Notification' in window)) {
    const standalone = (navigator as Navigator & { standalone?: boolean }).standalone
    return standalone === false ? 'homeScreen' : 'unsupported'
  }
  if (companion.workerFailed) return 'workerFailed'
  return Notification.permission === 'denied' ? 'denied' : ''
}

async function worker(): Promise<ServiceWorkerRegistration> {
  await registerOfflineNotice()
  if (companion.workerFailed) throw new PushFailure('workerFailed')
  let timer: ReturnType<typeof setTimeout> | undefined
  const late = new Promise<never>((_, reject) => {
    timer = setTimeout(() => reject(new PushFailure('failed')), 15_000)
  })
  try {
    return await Promise.race([navigator.serviceWorker.ready, late])
  } finally {
    clearTimeout(timer)
  }
}

function sameKey(current: ArrayBuffer | null, wanted: string): boolean {
  return Boolean(current) && encode(current!) === wanted
}

function encode(bytes: ArrayBuffer): string {
  return btoa(String.fromCharCode(...new Uint8Array(bytes)))
    .replaceAll('+', '-').replaceAll('/', '_').replaceAll('=', '')
}

// Runs on every start as well: the browser may have renewed its address, and
// the gateway forgets the subscription when a sign-in ends.
async function synchronize(): Promise<void> {
  const current = boundAccount()
  const status = await get(path) as { public_key?: unknown }
  if (!current()) return
  if (typeof status.public_key !== 'string') throw new PushFailure('failed')
  const registration = await worker()
  let subscription = await registration.pushManager.getSubscription()
  if (!current()) return
  if (subscription && !sameKey(subscription.options.applicationServerKey, status.public_key)) {
    await subscription.unsubscribe()
    subscription = null
  }
  try {
    if (!current()) return
    subscription ??= await registration.pushManager.subscribe({
      userVisibleOnly: true,
      applicationServerKey: status.public_key
    })
  } catch {
    throw new PushFailure(Notification.permission === 'denied' ? 'denied' : 'subscribeFailed')
  }
  if (!current()) return
  const { p256dh, auth } = subscription.toJSON().keys ?? {}
  const quiet = localQuiet.enabled && [localQuiet.from, localQuiet.to]
    .every(hour => Number.isInteger(hour) && hour >= 0 && hour <= 23)
  try {
    await writeJSON(path, 'PUT', {
      endpoint: subscription.endpoint,
      p256dh, auth,
      // The privacy curtain also covers what this browser is sent.
      show_content: state.content && !hubLayout.privacy,
      language: i18n.global.locale.value,
      quiet_from: quiet ? localQuiet.from : 0,
      quiet_to: quiet ? localQuiet.to : 0,
      time_zone: Intl.DateTimeFormat().resolvedOptions().timeZone || ''
    }, 204)
  } catch (error) {
    if (error instanceof ApiError && error.code === 'web_push_unsupported') {
      if (current()) await subscription.unsubscribe()
      throw new PushFailure('unsupportedService')
    }
    throw error
  }
}

async function run(busy: typeof state.busy, action: () => Promise<void>): Promise<void> {
  if (state.busy) return
  const current = boundAccount()
  if (!current()) return
  state.busy = busy
  state.health = ''
  state.problem = ''
  state.result = ''
  try {
    await action()
  } catch (error) {
    if (current()) state.problem = error instanceof PushFailure ? error.problem : 'failed'
  } finally {
    if (current()) state.busy = ''
  }
}

export function loadWebPush(): void {
  state.health = ''
  const value = saved()
  state.enabled = Boolean(value)
  state.content = value?.content ?? true
  state.result = ''
  state.problem = webPushObstacle()
}

export function enableWebPush(router: Router): Promise<void> {
  const current = boundAccount()
  return run('enable', async () => {
    if (!fixtureMode) {
      // First, while the browser still counts this as the user's click.
      const permission = await Notification.requestPermission()
      if (!current()) return
      if (permission !== 'granted') throw new PushFailure(permission === 'denied' ? 'denied' : 'dismissed')
      await synchronize()
    }
    if (!current()) return
    save(true)
    startWebPush(router, false)
  })
}

export function disableWebPush(): Promise<void> {
  const current = boundAccount()
  return run('disable', async () => {
    if (!fixtureMode) {
      await writeJSON(path, 'DELETE', undefined, 204)
      if (!current()) return
      await dropLocalSubscription()
    }
    if (!current()) return
    stopWebPush()
    save(false)
  })
}

async function dropLocalSubscription(onlyIfOff = false) {
  const current = boundAccount()
  const registration = await navigator.serviceWorker?.getRegistration('/')
  const subscription = await registration?.pushManager?.getSubscription()
  if (current() && (!onlyIfOff || (!state.enabled && !state.busy))) await subscription?.unsubscribe()
}

export function setWebPushContent(content: boolean): Promise<void> {
  if (state.busy) return Promise.resolve()
  state.health = ''
  state.content = content
  if (!state.enabled) return Promise.resolve()
  save(true)
  if (fixtureMode) return Promise.resolve()
  return run('content', synchronize)
}

// A status check never requests permission, sends a push or creates a subscription.
export function checkWebPush(): Promise<void> {
  const current = boundAccount()
  return run('check', async () => {
    if (fixtureMode) return
    const problem = webPushObstacle()
    if (problem) throw new PushFailure(problem)
    const registration = await navigator.serviceWorker.getRegistration('/')
    const subscription = await registration?.pushManager?.getSubscription()
    if (!current()) return
    const status = await get(path) as { public_key: string; subscribed: boolean; show_content: boolean }
    if (!current()) return
    if (state.enabled && Notification.permission !== 'granted') state.health = 'permission'
    else if (!state.enabled && !subscription && !status.subscribed) state.health = 'off'
    else state.health = state.enabled && status.subscribed && registration?.active && subscription &&
      sameKey(subscription.options.applicationServerKey, status.public_key) &&
      status.show_content === (state.content && !hubLayout.privacy) ? 'ready' : 'mismatch'
  })
}

export async function repairWebPush(router: Router): Promise<void> {
  if (!state.enabled || state.busy || fixtureMode) return
  const current = boundAccount()
  if (companion.workerFailed) await registerOfflineNotice()
  if (!current()) return
  if (webPushObstacle()) { state.problem = webPushObstacle(); return }
  if (Notification.permission !== 'granted') return enableWebPush(router)
  await run('repair', synchronize)
  if (!current() || state.problem) return
  startWebPush(router, false)
  await checkWebPush()
}

export function testWebPush(): Promise<void> {
  const current = boundAccount()
  return run('test', async () => {
    if (fixtureMode) {
      state.result = 'accepted'
      return
    }
    try {
      const { result } = await writeJSON(`${path}/test`, 'POST', undefined, 200, undefined, 20_000) as { result?: WebPushResult }
      if (!current()) return
      state.result = result || 'rejected'
      if (result === 'gone') {
        await dropLocalSubscription()
        if (!current()) return
        stopWebPush()
        save(false)
      }
    } catch (error) {
      if (!current()) return
      if (error instanceof ApiError && error.code === 'web_push_test_too_soon') state.result = 'tooSoon'
      else if (error instanceof ApiError && error.code === 'web_push_not_subscribed') {
        stopWebPush()
        save(false)
        state.result = 'gone'
      } else throw error
    }
  })
}

let stop: (() => void) | undefined

export function stopWebPush(): void {
  stop?.()
  stop = undefined
}

/** Resumes background notifications for the account that turned them on. */
export function startWebPush(router: Router, renew = true): void {
  stopWebPush()
  loadWebPush()
  if (fixtureMode) return
  if (!state.enabled) {
    // Somebody else is signed in on this browser now.
    localStorage.removeItem(storageKey)
    void dropLocalSubscription(true).catch(() => {})
    return
  }
  if (state.problem) return

  const clicks = new Map<string, () => void>()
  let active = true
  const signedIn = boundAccount()
  const current = () => active && signedIn()
  const container = navigator.serviceWorker
  const onMessage = (event: MessageEvent) => {
    if (!current() || (event.origin && event.origin !== location.origin) || event.data?.type !== 'nassimhub-open') return
    const click = clicks.get(event.data.tag)
    if (click) click()
    else openNotification(router, String(event.data.path || '/'))
  }
  container.addEventListener('message', onMessage)
  setNotificationWorker(input => {
    clicks.set(input.tag, input.onClick)
    if (clicks.size > 50) clicks.delete(clicks.keys().next().value!)
    void container.ready.then(registration => {
      if (!current() || !state.enabled || hubLayout.privacy) return
      const target = input.tag.startsWith('modemdeck-sms-') ? '/messages'
        : input.tag.startsWith('modemdeck-call-') ? '/calls' : input.tag === 'fleet-alert' ? '/center/fleet' : '/'
      return registration.showNotification(state.content ? input.title : 'NasSimHub', {
        body: state.content ? input.body : '', tag: input.tag, icon: '/pwa-icon-192.png', data: { path: target }
      })
    }).catch(() => {})
  })

  let timer: ReturnType<typeof setTimeout> | undefined
  const refresh = () => void synchronize().then(() => { if (current()) state.problem = '' }, error => {
    if (!current()) return
    // Offline at start is normal; anything the user can act on is shown.
    if (error instanceof PushFailure && error.problem !== 'failed') state.problem = error.problem
  })
  const unwatch: WatchStopHandle = watch(
    [() => hubLayout.privacy, () => ({ ...localQuiet }), () => i18n.global.locale.value],
    () => {
      clearTimeout(timer)
      timer = setTimeout(refresh, 800)
    }
  )
  stop = () => {
    active = false
    clearTimeout(timer)
    unwatch()
    container.removeEventListener('message', onMessage)
    setNotificationWorker()
  }
  if (renew) refresh()
  void router.isReady().then(() => {
    if (current() && router.currentRoute.value.query.push) void openNotification(router, router.currentRoute.value.fullPath)
  })
}

export async function threadReference(key: string): Promise<string> {
  const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(key))
  return [...new Uint8Array(digest)].slice(0, 8).map(byte => byte.toString(16).padStart(2, '0')).join('')
}

async function openNotification(router: Router, target: string): Promise<void> {
  if (!/^\/(?:calls(?:\?(?:voicemail=1|filter=missed))?|messages(?:\?push=[a-f0-9]{16})?|center\/(?:followups|companion|fleet)|network\/direct)?$/.test(target)) return
  const current = boundAccount()
  const url = new URL(target, location.origin)
  const reference = url.searchParams.get('push')
  if (url.pathname !== '/messages' || !reference) {
    await router.push(target)
    return
  }
  // A freshly opened page still has the reference in its address; replace it.
  const open = router.currentRoute.value.query.push ? router.replace : router.push
  await refreshThreads().catch(() => {})
  if (!current()) return
  for (const thread of threadsResource.data) {
    if (await threadReference(thread.key) === reference) {
      if (!current()) return
      await open(messageThreadRoute(thread.key))
      return
    }
  }
  if (current()) await open({ name: 'messages' })
}
