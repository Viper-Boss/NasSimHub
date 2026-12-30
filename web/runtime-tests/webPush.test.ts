import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { get, writeJSON } from '../src/api/client'
import { ApiError } from '../src/api/types'
import { i18n } from '../src/i18n'
import BackgroundPush from '../src/components/BackgroundPush.vue'
import { resumeWebPush, setNotificationWorker, showBrowserNotification } from '../src/state/browserNotifications'
import { hubLayout, localQuiet } from '../src/state/hubLayout'
import { sessionState } from '../src/state/session'
import { threadsResource } from '../src/state/workspace'
import {
  checkWebPush, repairWebPush, setWebPushContent,
  disableWebPush, enableWebPush, loadWebPush, startWebPush, stopWebPush, testWebPush, threadReference,
  webPushObstacle, webPushState
} from '../src/state/webPush'

vi.mock('../src/api/client', () => ({
  fixtureMode: false, get: vi.fn(), writeJSON: vi.fn()
}))
vi.mock('../src/state/session', async () => ({
  sessionState: (await import('vue')).reactive({ status: 'authenticated', userID: 'alice' })
}))
vi.mock('../src/state/companion', () => ({
  companion: { workerFailed: false }, registerOfflineNotice: vi.fn(async () => {})
}))
vi.mock('../src/state/workspace', () => ({
  threadsResource: { data: [] as { key: string }[] }, refreshThreads: vi.fn(async () => null)
}))

const publicKey = 'AQID'
let permission: NotificationPermission
let subscription: ReturnType<typeof browserSubscription> | null
let onMessage: ((event: { data: unknown }) => void) | undefined
const subscribe = vi.fn()
const showNotification = vi.fn(async () => {})

function browserSubscription(key = [1, 2, 3]) {
  return {
    endpoint: 'https://push.example/browser',
    options: { applicationServerKey: new Uint8Array(key).buffer },
    toJSON: () => ({ keys: { p256dh: 'point', auth: 'secret' } }),
    unsubscribe: vi.fn(async () => { subscription = null; return true })
  }
}
function newRouter() {
  const component = { template: '<div />' }
  return createRouter({ history: createMemoryHistory(), routes: [
    { path: '/', component }, { path: '/calls', component },
    { path: '/messages/:threadRef?', name: 'messages', component }
  ] })
}
const puts = () => vi.mocked(writeJSON).mock.calls.filter(call => call[1] === 'PUT').map(call => call[2] as Record<string, unknown>)

beforeEach(() => {
  vi.clearAllMocks()
  localStorage.clear()
  permission = 'default'
  subscription = null
  sessionState.userID = 'alice'
  threadsResource.data = []
  Object.assign(localQuiet, { enabled: false, from: 23, to: 7 })
  hubLayout.privacy = false
  vi.mocked(get).mockResolvedValue({ public_key: publicKey, subscribed: false, show_content: false })
  vi.mocked(writeJSON).mockResolvedValue(undefined)
  subscribe.mockImplementation(async () => (subscription = browserSubscription()))
  const registration = {
    active: {},
    showNotification,
    pushManager: { getSubscription: async () => subscription, subscribe }
  }
  vi.stubGlobal('isSecureContext', true)
  vi.stubGlobal('PushManager', class {})
  vi.stubGlobal('Notification', class {
    static get permission() { return permission }
    static async requestPermission() { return (permission = permission === 'default' ? 'granted' : permission) }
  })
  Object.defineProperty(navigator, 'serviceWorker', { configurable: true, value: {
    ready: Promise.resolve(registration), getRegistration: async () => registration,
    addEventListener: (_: string, handler: typeof onMessage) => { onMessage = handler },
    removeEventListener: () => { onMessage = undefined }
  } })
})
afterEach(() => { stopWebPush(); vi.useRealTimers(); vi.unstubAllGlobals() })

it('subscribes with the gateway key and turns off on both sides', async () => {
  await enableWebPush(newRouter())
  expect(webPushState).toMatchObject({ enabled: true, problem: '' })
  expect(subscribe).toHaveBeenCalledWith({ userVisibleOnly: true, applicationServerKey: publicKey })
  expect(puts()).toEqual([expect.objectContaining({
    endpoint: 'https://push.example/browser', p256dh: 'point', auth: 'secret', show_content: true, quiet_from: 0, quiet_to: 0
  })])
  const { unsubscribe } = subscription!
  await disableWebPush()
  expect(writeJSON).toHaveBeenLastCalledWith('/api/v1/account/web-push', 'DELETE', undefined, 204)
  expect(unsubscribe).toHaveBeenCalled()
  expect(webPushState.enabled).toBe(false)
  expect(localStorage.length).toBe(0)
})

it('explains each way that turning it on can fail and leaves it off', async () => {
  permission = 'denied'
  await enableWebPush(newRouter())
  expect(webPushState).toMatchObject({ enabled: false, problem: 'denied' })
  permission = 'granted'
  subscribe.mockRejectedValueOnce(new DOMException('push service error', 'AbortError'))
  await enableWebPush(newRouter())
  expect(webPushState).toMatchObject({ enabled: false, problem: 'subscribeFailed' })
  vi.mocked(writeJSON).mockRejectedValueOnce(new ApiError('no', 422, 'web_push_unsupported'))
  await enableWebPush(newRouter())
  expect(webPushState).toMatchObject({ enabled: false, problem: 'unsupportedService' })
  expect(subscription).toBeNull()
  expect(puts()).toHaveLength(1)
})

it('renews at start, replacing a subscription made for another gateway key', async () => {
  permission = 'granted'
  localStorage.setItem('nassimhub.push', JSON.stringify({ user: 'alice', content: false }))
  const old = subscription = browserSubscription([9])
  startWebPush(newRouter())
  await flushPromises()
  expect(old.unsubscribe).toHaveBeenCalled()
  expect(puts()).toEqual([expect.objectContaining({ show_content: false })])
})

it('never carries one person\'s choice over to the next account', async () => {
  permission = 'granted'
  localStorage.setItem('nassimhub.push', JSON.stringify({ user: 'alice', content: true }))
  const old = subscription = browserSubscription()
  sessionState.userID = 'bob'
  await resumeWebPush(newRouter())
  await flushPromises()
  expect(old.unsubscribe).toHaveBeenCalled()
  expect(puts()).toEqual([])
  expect(localStorage.length).toBe(0)
})

it('hides content behind the privacy curtain and sends quiet hours', async () => {
  vi.useFakeTimers()
  await enableWebPush(newRouter())
  hubLayout.privacy = true
  localQuiet.enabled = true
  await vi.advanceTimersByTimeAsync(1000)
  expect(puts().at(-1)).toMatchObject({ show_content: false, quiet_from: 23, quiet_to: 7 })
  expect(JSON.stringify(puts())).not.toContain('vip')
})

it('opens the right place when a notification is tapped', async () => {
  const router = newRouter()
  await enableWebPush(router)
  const key = 'line_fixture|+12025550106'
  expect(await threadReference(key)).toBe('a198f82f29685e53')
  threadsResource.data = [{ key: 'line_other|1' }, { key }] as never
  onMessage!({ data: { type: 'nassimhub-open', path: '/messages?push=a198f82f29685e53' } })
  await vi.waitFor(() => expect(router.currentRoute.value.params.threadRef).toMatch(/^m_/))
  expect(router.currentRoute.value.fullPath).not.toContain('2025550106')
  onMessage!({ data: { type: 'nassimhub-open', path: '/calls' } })
  await vi.waitFor(() => expect(router.currentRoute.value.path).toBe('/calls'))
  onMessage!({ data: { type: 'nassimhub-open', path: 'https://evil.example/calls' } })
  await flushPromises()
  expect(router.currentRoute.value.path).toBe('/calls')
})

it('sends page alerts through the worker so a push replaces them', async () => {
  await enableWebPush(newRouter())
  localStorage.setItem('modemdeck.browserNotifications', 'enabled')
  const onClick = vi.fn()
  expect(showBrowserNotification({ title: 'a', body: 'b', tag: 'modemdeck-sms-7', onClick })).toBe(true)
  await flushPromises()
  expect(showNotification).toHaveBeenCalledWith('a', expect.objectContaining({ tag: 'modemdeck-sms-7' }))
  onMessage!({ data: { type: 'nassimhub-open', path: '/', tag: 'modemdeck-sms-7' } })
  expect(onClick).toHaveBeenCalledOnce()
  setNotificationWorker()
})

it('tells iPhone users to open the Home Screen app', () => {
  vi.stubGlobal('PushManager', undefined)
  Reflect.deleteProperty(window, 'PushManager')
  Object.defineProperty(navigator, 'standalone', { configurable: true, value: false })
  expect(webPushObstacle()).toBe('homeScreen')
  Reflect.deleteProperty(navigator, 'standalone')
  expect(webPushObstacle()).toBe('unsupported')
})

it('reports the test result in the panel', async () => {
  permission = 'granted'
  const router = newRouter()
  await enableWebPush(router)
  loadWebPush()
  i18n.global.locale.value = 'zh-CN'
  const panel = mount(BackgroundPush, { global: { plugins: [i18n, router] } })
  vi.mocked(writeJSON).mockResolvedValueOnce({ result: 'unreachable' })
  await panel.findAll('button')[0]!.trigger('click')
  await flushPromises()
  expect(panel.get('[role=status]').text()).toContain('MODEMDECK_WEB_PUSH_PROXY')
  vi.mocked(writeJSON).mockResolvedValueOnce({ result: 'gone' })
  await testWebPush()
  await flushPromises()
  expect(webPushState).toMatchObject({ enabled: false, result: 'gone' })
  expect(panel.get('button').text()).toBe('开启后台通知')
  panel.unmount()
})

it('checks both subscriptions without sending and repairs only on request', async () => {
  const router = newRouter()
  loadWebPush()
  await checkWebPush()
  expect(webPushState.health).toBe('off')
  expect(permission).toBe('default')
  expect(subscribe).not.toHaveBeenCalled()
  expect(writeJSON).not.toHaveBeenCalled()
  await enableWebPush(router)
  await checkWebPush()
  expect(webPushState.health).toBe('mismatch')
  expect(puts()).toHaveLength(1)
  vi.mocked(get).mockResolvedValue({public_key:publicKey,subscribed:true,show_content:true})
  await repairWebPush(router)
  expect(webPushState.health).toBe('ready')
  expect(puts()).toHaveLength(2)
  expect(showNotification).not.toHaveBeenCalled()
})

it('drops pending activation on account change',async()=>{
  const pending=Promise.withResolvers<unknown>()
  vi.mocked(get).mockReturnValueOnce(pending.promise)
  const waiting=enableWebPush(newRouter())
  await flushPromises()
  sessionState.userID='bob'
  pending.resolve({public_key:publicKey})
  await waiting
  expect(webPushState.enabled).toBe(false)
  expect(writeJSON).not.toHaveBeenCalled()
  expect(localStorage.getItem('nassimhub.push')).toBeNull()
})

it('ignores a stale unsubscribe after a different account has subscribed', async () => {
  await enableWebPush(newRouter())
  const pending = Promise.withResolvers<ServiceWorkerRegistration | undefined>()
  const lookup = navigator.serviceWorker.getRegistration
  vi.spyOn(navigator.serviceWorker, 'getRegistration').mockReturnValueOnce(pending.promise)
  const waiting = disableWebPush()
  await flushPromises()
  sessionState.userID = 'bob'
  await enableWebPush(newRouter())
  const active = subscription!
  pending.resolve(await lookup('/'))
  await waiting
  expect(active.unsubscribe).not.toHaveBeenCalled()
  expect(webPushState.enabled).toBe(true)
  expect(JSON.parse(localStorage.getItem('nassimhub.push')!).user).toBe('bob')
})

it('limits notification navigation and keeps preview preferences on foreground fallback',async()=>{
  const router=newRouter()
  await enableWebPush(router)
  await setWebPushContent(false)
  localStorage.setItem('modemdeck.browserNotifications','enabled')
  showBrowserNotification({ title:'private title', body:'private body',tag:'modemdeck-sms-6',onClick:vi.fn() })
  await flushPromises()
  expect(showNotification).toHaveBeenCalledWith('NasSimHub',expect.objectContaining({body:'',data:{path:'/messages'}}))
  onMessage!({data:{type:'nassimhub-open',path:'/calls?filter=missed'}})
  await vi.waitFor(()=>expect(router.currentRoute.value.fullPath).toBe('/calls?filter=missed'))
  for(const path of ['/messages?push=notvalid','https://other.example/messages','/settings/users']){
    onMessage!({data:{type:'nassimhub-open',path}})
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/calls?filter=missed')
  }
})
