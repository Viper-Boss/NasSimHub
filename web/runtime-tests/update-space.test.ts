import { expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import FleetVersions from '../src/components/FleetVersions.vue'
import { packageSize, stickSpace, usableSpace } from '../src/components/updateSpace'

const { list, metrics, status } = vi.hoisted(() => ({
  list: vi.fn(), metrics: vi.fn(), status: {}
}))
vi.mock('../src/api/client', () => ({ fixtureMode: false, writeJSON: list, getSystemMetrics: metrics }))
vi.mock('../src/state/autoUpdate', () => ({ autoUpdateState: { status } }))
vi.mock('../src/state/workspace', () => ({ bootstrapResource: {data: null}, lineLabel: vi.fn() }))

const MiB = 1024 ** 2
const stick = { kind: 'ufi001c', epoch: 223, tag: 'r223', phase: 'ready' as const, total: 27 * MiB, done: 27 * MiB }
const hub = { kind: 'hub', tag: 'v1.223.0', phase: 'ready' as const, total: 73 * MiB, done: 73 * MiB }
const catalog = { checking: false, failed: false, items: [stick, hub] }
const board = { online: true, resources: { firmware_epoch: 220, app_storage_free_bytes: 59 * MiB, app_storage_total_bytes: 800 * MiB } }

it('only projects exact non-ambiguous releases, never a common epoch alone', () => {
  expect(packageSize(catalog, 'hub', hub)).toBe(hub.total)
  expect(packageSize(catalog, stick.kind, stick)).toBe(stick.total)
  for (const bad of [undefined, 'ufi003-v02']) expect(packageSize(catalog, bad, stick)).toBeNull()
  for (const bad of [{ epoch: 222 }, { tag: 'r224' }]) expect(packageSize(catalog, stick.kind, {...stick, ...bad})).toBeNull()
  for (const bad of [{ failed: true }, { checking: true }, { items: [stick, stick] }, { items: [{...stick, total: 0}] }]) {
    expect(packageSize({...catalog, ...bad}, stick.kind, stick)).toBeNull()
  }
})

it('does not borrow another volume or assume recovery of any bytes', () => {
  expect(usableSpace(0, 1)).toBe(0)
  for (const bad of [undefined, null, -1, 5, Infinity, 0.5]) expect(usableSpace(bad, 4)).toBeNull()
  expect(stickSpace({...board, online: false}, stick.total).free).toBeNull()
  expect(stickSpace(board, stick.total)).toMatchObject({ margin: 32 * MiB, low: true })
  expect(stickSpace(board, stick.total - 1)).toMatchObject({ low: false })
  expect(stickSpace(board, null).margin).toBeNull()
  expect(stickSpace(board, 60 * MiB).margin).toBe(-MiB)
})

it('shows the host volume separately and drops offline or superseded readings', async () => {
  Object.assign(status, { ...catalog, latest: [hub, stick], native: true, current: 'v1.220.0', checked: '', boards: { demo: stick.kind } })
  list.mockResolvedValueOnce({ devices: [{ ...board, id: 'demo' }] })
    .mockResolvedValue({ devices: [{ ...board, id: 'demo', online: false }] })
  const host = { flash_free_bytes: 510 * MiB, flash_total_bytes: 999 * MiB }
  metrics.mockResolvedValueOnce({ host, available: false }).mockResolvedValue({ ...host })
  const view = mount(FleetVersions, {global:{plugins:[createI18n({legacy:false,locale:'en'})]}})
  try {
    await flushPromises()
    expect(view.text()).toContain('510.0 MiB')
    expect(view.text()).toContain('73.0 MiB')
    expect(view.text()).toContain('32.0 MiB')
    expect(view.findAll('details.low')).toHaveLength(2)
    expect(view.text()).toContain('ReclaimableUnknown')
    await view.vm.refresh()
    await flushPromises()
    expect(view.text()).not.toContain('510.0 MiB')
    expect(view.text()).not.toContain('59.0 MiB')
    expect(list.mock.calls.every(c => c[2].action === 'list')).toBe(true)
  } finally { view.unmount() }
})
