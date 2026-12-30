import { afterEach, expect, it, vi } from 'vitest'
import * as bridge from '../src/state/androidBridge'
import {
  clearEndedAndroidCalls,
  initializeAndroidCompanion,
  sendAndroidNotification,
  shutdownAndroidCompanion
} from '../src/state/androidCompanion'

function connect() {
  Object.defineProperty(window, 'isSecureContext', { value: true, configurable: true })
  vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('WebView NasSimHubAndroid/1')
  initializeAndroidCompanion()
  const port = { postMessage: vi.fn(), close: vi.fn(), onmessage: (_event: { data: string }) => {} }
  const event = new MessageEvent('message', { data: 'nassimhub.android/1' })
  Object.defineProperty(event, 'ports', { value: [port] })
  window.dispatchEvent(event)
  expect(port.postMessage).toHaveBeenCalledWith('ready')
  port.onmessage({ data: 'enabled' })
  return port
}

afterEach(() => {
  bridge.shutdownAndroidCompanion()
  shutdownAndroidCompanion()
  vi.restoreAllMocks()
  window.localStorage.removeItem('nassimhub.push')
  document.documentElement.classList.remove('hub-private')
  Reflect.deleteProperty(window, 'isSecureContext')
})

it('drops a queued Android alert when logout precedes the lazy module load', async () => {
  Object.defineProperty(window, 'isSecureContext', { value: true, configurable: true })
  const ua = vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Browser')
  const alert = { tag: 'modemdeck-call-1', onClick: vi.fn() }
  bridge.initializeAndroidCompanion()
  expect(bridge.sendAndroidNotification(alert)).toBe(false)
  ua.mockReturnValue('WebView NasSimHubAndroid/1')
  bridge.initializeAndroidCompanion()
  expect(bridge.sendAndroidNotification(alert)).toBe(true)
  bridge.shutdownAndroidCompanion()
  await vi.dynamicImportSettled()
  expect(sendAndroidNotification(alert)).toBe(false)
  bridge.initializeAndroidCompanion()
  await vi.dynamicImportSettled()
  const port = connect()
  expect(port.postMessage).toHaveBeenCalledTimes(1)
  expect(bridge.sendAndroidNotification(alert)).toBe(true)
  expect(port.postMessage).toHaveBeenCalledTimes(2)
})

it('redacts identifiers, rejects stale actions and routes each call once', () => {
  const port = connect()
  const alert = { tag: 'modemdeck-call-private-number', onClick: vi.fn(), onCallAction: vi.fn() }
  expect(sendAndroidNotification(alert)).toBe(true)
  expect(sendAndroidNotification(alert)).toBe(true)
  expect(port.postMessage).toHaveBeenCalledTimes(2)
  const incoming = port.postMessage.mock.calls[1]![0] as string
  expect(incoming).toMatch(/^call:[0-9a-f]{32}$/)
  port.onmessage({ data: incoming.replace('call:', 'answer:') })
  port.onmessage({ data: incoming.replace('call:', 'reject:') })
  expect(alert.onCallAction.mock.calls).toEqual([['answer']])
  sendAndroidNotification(alert)
  const stale = port.postMessage.mock.calls[2]![0] as string
  clearEndedAndroidCalls([])
  expect(port.postMessage).toHaveBeenLastCalledWith(stale.replace('call:', 'end:'))
  port.onmessage({ data: stale.replace('call:', 'reject:') })
  expect(alert.onCallAction).toHaveBeenCalledTimes(1)
})

it('respects worker selection, private mode and native opt out', () => {
  const port = connect()
  const alert = { tag: 'modemdeck-sms-secret', onClick: vi.fn() }
  window.localStorage.setItem('nassimhub.push', 'enabled')
  expect(sendAndroidNotification(alert)).toBe(false)
  window.localStorage.removeItem('nassimhub.push')
  document.documentElement.classList.add('hub-private')
  expect(sendAndroidNotification(alert)).toBe(false)
  document.documentElement.classList.remove('hub-private')
  port.onmessage({ data: 'disabled' })
  expect(sendAndroidNotification(alert)).toBe(false)
  expect(port.postMessage).toHaveBeenCalledTimes(1)
  port.onmessage({ data: 'enabled' })
  expect(sendAndroidNotification(alert)).toBe(true)
  expect(port.postMessage).toHaveBeenLastCalledWith(expect.stringMatching(/^sms:[a-f0-9]{32}$/))
})
