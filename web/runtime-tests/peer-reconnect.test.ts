import { expect, it, vi } from 'vitest'
import { gateway } from '../src/api/client'

it('recovers closed subscriptions once, backs off on broken events and cancels pending retries', async () => {
  vi.useFakeTimers()
  const seen: Stream[] = []
  class Stream extends EventTarget {
    static CLOSED = 2
    readyState = 0
    onerror?: () => void
    constructor() { super(); seen.push(this) }
    close() { this.readyState = Stream.CLOSED }
    fail() { this.close(); this.onerror?.() }
  }
  vi.stubGlobal('EventSource', Stream)
  const stop = gateway.subscribeMessageEvents({ onMessage: vi.fn() })
  try {
    seen[0]!.onerror?.()
    expect(seen).toHaveLength(1)
    seen[0]!.fail()
    seen[0]!.fail()
    vi.advanceTimersByTime(1000)
    expect(seen).toHaveLength(2)
    seen[1]!.dispatchEvent(new MessageEvent('sms', { data: 'bad' }))
    await Promise.resolve()
    vi.advanceTimersByTime(1500)
    expect(seen).toHaveLength(2)
    window.dispatchEvent(new Event('online'))
    expect(seen).toHaveLength(3)
    seen[2]!.fail()
    stop()
    vi.advanceTimersByTime(60000)
    window.dispatchEvent(new Event('online'))
    expect(seen).toHaveLength(3)
  } finally {
    stop()
    vi.unstubAllGlobals()
    vi.useRealTimers()
  }
})
