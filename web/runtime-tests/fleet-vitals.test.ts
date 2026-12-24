import { describe, expect, it } from 'vitest'
import type { LineSummary } from '../src/api/types'
import { moduleRows, nodeSignal, readModuleRoutes, type Point } from '../src/state/moduleContacts'
import { elapsed, imsText, warnings } from '../src/i18n/fleetVitals'
import { vitalSeries } from '../src/state/vitalSeries'

const pts = (n: number, cpu: number | null, uptime = n) => ({
  at: new Date(1710000000000 + n * 1000).toISOString(),
  cpu, signal: 0, temperature: null, memory: 10, free: 1024 * 1024, uptime
} satisfies Point)
const device = {
  id: 'stick', line_epoch: 2, registered: true, online: true,
  paths: { wifi:{address:'192.0.2.1', certificate:'do-not-copy'} },
  resources:{temperature_c:38.1,uptime_seconds:5555},
  diagnostics:{signal:0,voice:'volte',online_seconds:0,history:[pts(1,0)]}
}

describe('per SIM health', () => {
  it('requires the exact epoch and admin view before binding measurements', () => {
    const routes = readModuleRoutes({devices:[device]})
    const lines = [{ device_imei:'stick', iccid:'rsh:stick:2',phone_number:'123' }] as LineSummary[]
    const [row] = moduleRows(lines,[],routes,true)
    expect(row!.vitals).toMatchObject({temperature:38.1,online:0,signal:0,history:[]})
    expect(JSON.stringify(row)).not.toContain('do-not-copy')
    expect(moduleRows(lines,[],routes,false)[0]?.vitals).toBeUndefined()
    lines[0]!.iccid='rsh:stick:1'
    expect(moduleRows(lines,[],routes,true)[0]?.vitals).toBeUndefined()
    expect(imsText(row!.vitals!.ims,'en')).toBe('VoLTE')
    expect(warnings(row!.vitals!,'en')).toContain('Weak cellular')
    expect(elapsed(row!.vitals!.online,'en')).toBe('0s')
  })
  it('keeps history but suppresses stale metrics when the device disconnects', () => {
    const current = readModuleRoutes({ devices:[{...device,online:false}] },true).get('stick')!.vitals
    expect(current).toMatchObject({active:false,temperature:null,signal:null,online:null,ims:'unknown',alerts:['offline']})
    expect(current.history).toHaveLength(1)
  })
  it('uses actual LTE dBm only without quality and never falls back to stale signal', () => {
    const current = (rsrp: unknown, signal: unknown = null, registered = true, online = true) => {
      const diagnostics = { signal, rsrp, history: [{ ...pts(1, 1), rsrp: -90 }] }
      const devices = [{ ...device, registered, online, diagnostics }]
      return readModuleRoutes({ devices }, true).get('stick')!.vitals
    }
    const lte = current(-112)
    expect(nodeSignal(lte)).toBe('-112 dBm')
    expect(lte.signal).toBeNull()
    expect(warnings(lte, 'en')).not.toContain('Weak cellular')
    expect(nodeSignal(current(-112, 0))).toBe('0%')
    expect(nodeSignal(current(-112, 65))).toBe('65%')
    expect(nodeSignal(current(-112, 101))).toBe('-112 dBm')
    for (const invalid of [undefined, null, -161, -39, NaN, '-112']) {
      expect(nodeSignal(current(invalid))).toBeNull()
    }
    for (const stale of [current(-112, 66, false), current(-112, 66, true, false)]) {
      expect(stale.rsrp).toBeNull()
      expect(nodeSignal(stale)).toBeNull()
      expect(vitalSeries(stale.history, 'rsrp')?.last).toBe(-90)
    }
  })
  it('plots LTE reference power independently of percentage, retaining gaps and negative units', () => {
    const points = [-160, -120, undefined, -40, -39, -98, null].map((rsrp, i) => ({
      ...pts(1 + 15 * i, null), signal: i === 2 ? 77 : null, rsrp
    }))
    const chart = vitalSeries(points, 'rsrp')!
    expect(chart.dots.map(d => d.value)).toEqual([-160, -120, -40, -98])
    expect(chart.dots[0]!.y).toBeGreaterThan(chart.dots[2]!.y)
    expect(chart.path.match(/M/g)).toHaveLength(3)
    expect(chart.last).toBeNull()
    expect(vitalSeries(points, 'signal')?.dots.map(d => d.value)).toEqual([77])
    expect(vitalSeries([pts(1, 1)], 'rsrp')).toBeNull()
  })
  it('does not bridge gaps, nulls or restarts or convert a missing sample to zero', () => {
    const data = [pts(1,0),pts(16,null),pts(31,5),pts(151,8),pts(166,12,3),pts(181,null)]
    const chart = vitalSeries(data,'cpu')!
    expect(chart.path.match(/M/g)).toHaveLength(4)
    expect(chart.last).toBeNull()
    expect(chart.min).toBe(0)
    expect(vitalSeries(data,'free')?.min).toBe(1)
    expect(vitalSeries(data,'temperature')).toBeNull()
    expect(vitalSeries(data,'signal')?.max).toBe(0)
  })
})
