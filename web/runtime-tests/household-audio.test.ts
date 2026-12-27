import { it, expect } from 'vitest'
import { bindGroup, syncGroup, routeStages } from '../src/utils/householdCalls'
import { soundMeter, diagnostic } from '../src/utils/voiceLevels'
import type { SIPLineRoute, SIPConfiguration } from '../src/api/sip'
it('shares ordered extension groups, renders a truthful plan and leaves the fallback independent', () => {
  const a: SIPLineRoute = {
    line_id: 'a',
    selector: 1,
    ring: [],
    fallback: ['102', '103'],
    sequential: true,
  }
  const b: SIPLineRoute = { line_id: 'b', selector: 2, ring: [], ring_seconds: 7 }
  const members = ['101', '102']
  const c = { lines: [a, b], groups: [{ id: 'home', name: 'home', members }] } as SIPConfiguration
  bindGroup(c, a, 'home')
  bindGroup(c, b, 'home')
  expect(routeStages(a)).toEqual([
    { members: ['101'], start: 0, end: 10 },
    { members: ['102'], start: 10, end: 20 },
    { members: ['103'], start: 20, end: 30 },
  ])
  expect(routeStages(b)).toEqual([{ members, start: 0, end: 7 }])
  members.reverse()
  expect(a.ring).toEqual(['101', '102'])
  syncGroup(c, 'home')
  expect(a.ring[0]).toBe('102')
  bindGroup(c, b, '')
  members.pop()
  syncGroup(c, 'home')
  expect(b.ring.length).toBe(2)
  expect(a.ring.length).toBe(1)
})
it('separates sparse quiet readings from intentional mute, bad input and timer suspension', () => {
  const m = soundMeter(),
    silence = new Float32Array(512)
  for (let i = 0; i <= 5000; i += 200) m(silence, i)
  expect(diagnostic(m(silence, 5200))).toBe('quiet')
  expect(diagnostic(m(null, 5250))).toBe('missing')
  expect(m(silence, 5500).silence).toBe(0)
  expect(m(silence, 16500).silence).toBe(0)
  expect(m(Float32Array.of(NaN), 17000).db).toBeNull()
  expect(diagnostic(m(null, 17200), true)).toBe('quiet')
})
it('rejects single peak false positives and detects sustained clipping on either direction', () => {
  const mic = soundMeter(),
    receive = soundMeter()
  const wave = new Float32Array(512).fill(0.1)
  wave[5] = 1
  expect(mic(wave, 0).clips).toBe(0)
  wave.fill(1)
  mic(wave, 200)
  mic(wave, 400)
  expect(diagnostic(mic(wave, 600))).toBe('clipped')
  expect(receive(wave.fill(0.1), 600)).toMatchObject({ db: -20, clips: 0 })
})
