import { expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import FleetVersions from '../src/components/FleetVersions.vue'
import { checkRetention, packageSize, stickSpace, usableSpace } from '../src/components/updateSpace'

const { list, metrics, status } = vi.hoisted(() => ({
  list: vi.fn(), metrics: vi.fn(), status: {}
}))
// The rollout panel reads its own policy without probing a device. Keep the
// endpoint under test separate from that local settings request.
vi.mock('../src/api/client', () => ({ fixtureMode: false, writeJSON: (...args: [string, string, { action: string }, ...unknown[]]) =>
  args[2].action === 'rollout_status' ? Promise.resolve({revision:0, ids:[], stage:'off', index:0}) : list(...args),
getSystemMetrics: metrics }))
vi.mock('../src/state/autoUpdate', () => ({ autoUpdateState: { status } }))
vi.mock('../src/state/workspace', () => ({ bootstrapResource: {data: null}, lineLabel: vi.fn() }))

const MiB = 1024 ** 2
const stick = { kind: 'ufi001c', epoch: 223, tag: 'r223', phase: 'ready' as const, total: 27 * MiB, done: 27 * MiB }
const hub = { kind: 'hub', tag: 'v1.223.0', phase: 'ready' as const, total: 73 * MiB, done: 73 * MiB }
const catalog = { checking: false, failed: false, items: [stick, hub] }
const board = { online: true, resources: { firmware_epoch: 220, app_storage_free_bytes: 59 * MiB, app_storage_total_bytes: 800 * MiB } }

it('checks retention without a published package and rejects stale, unordered or oversized inventories', async () => {
  const result = {protected_epochs: [220, 219, 218], reclaimable_bytes: 0, available_bytes: 65 * MiB}
  for (const epochs of [[219], [220, 220], [220, 221], [220, 219, 218, 217], []]) {
    expect(checkRetention({...result, protected_epochs: epochs}, 220)).toBeNull()
  }
  expect(checkRetention({...result, reclaimable_bytes: -1}, 220)).toBeNull()
  Object.assign(status, {...catalog, items: [], latest: [], native: false, boards: {demo: stick.kind}})
  const route = {address: '192.0.2.2', certificate: 'ab'.repeat(32)}
  const device = {...board, id: 'demo', paths: {wifi: route}, line_epoch: 4, update_authorized: true}
  list.mockReset().mockResolvedValueOnce({devices: [device]}).mockResolvedValueOnce(result)
  const view = mount(FleetVersions, {global:{plugins:[createI18n({legacy:false,locale:'en'})]}})
  try {
    await flushPromises()
    expect(list).toHaveBeenCalledTimes(1)
    await view.get('details.space button').trigger('click')
    await flushPromises()
    expect(list.mock.calls[1]?.[2]).toEqual({action:'update_retention', id:'demo', target:{...route,line_epoch:4,installed:220}})
    expect(view.text()).toContain('1.220 · 1.219 · 1.218')
    expect(view.text()).toContain('65.0 MiB')
    expect(view.text()).not.toContain('Trial short')
  } finally { view.unmount() }
})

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

it('checks a pinned device only on demand, expires readings and discards late results', async () => {
  vi.useFakeTimers()
  const pkg = {...stick, total: 22 * MiB, done: 22 * MiB}
  Object.assign(status, {...catalog, items: [pkg], latest: [pkg], native: false, boards: {demo: pkg.kind}})
  const route = {address: '192.0.2.2', certificate: 'ab'.repeat(32)}
  const device = {...board, id: 'demo', paths: {wifi: route}, line_epoch: 4, update_authorized: true}
  const result = {package_bytes: pkg.total, available_bytes: 58 * MiB, upload_required: 38 * MiB, trial_required: 64 * MiB,
    protected_epochs: [220, 219], reclaimable_bytes: 7 * MiB}
  list.mockReset().mockResolvedValueOnce({devices: [device]}).mockResolvedValueOnce(result)
  const view = mount(FleetVersions, {global:{plugins:[createI18n({legacy:false,locale:'en'})]}})
  try {
    await flushPromises()
    expect(list).toHaveBeenCalledTimes(1)
    await view.get('details.space button').trigger('click')
    await flushPromises()
    expect(list.mock.calls[1]?.[2]).toEqual({action:'update_space', id: 'demo', package_bytes: pkg.total, target: {...route, line_epoch: 4, installed: 220}})
    expect(view.text()).toContain('Trial short by 6.0 MiB')
    expect(view.text()).toContain('Requires cleanup and recheck')
    expect(view.text()).toContain('1.219')
    await vi.advanceTimersByTimeAsync(60001)
    expect(view.text()).not.toContain('Trial short')
    let finish!: (v: unknown) => void
    list.mockImplementationOnce(() => new Promise(resolve => {finish = resolve})).mockResolvedValueOnce({devices: [{...device, online: false}]})
    await view.get('details.space button').trigger('click')
    await view.vm.refresh()
    finish(result)
    await flushPromises()
    expect(view.text()).not.toContain('Trial short')
    expect(view.find('details.space button').exists()).toBe(false)
  } finally { view.unmount(); vi.useRealTimers() }
})

it('keeps upload independent of cleanup and distinguishes incomplete trial checks', async () => {
  const {checkSpace, spaceSummary} = await import('../src/components/updateSpace')
  const p = {package_bytes: 1024, available_bytes: 2047, upload_required: 2048, reclaimable_bytes: 5000}
  expect(checkSpace(p, 1234)).toBeNull()
  expect(checkSpace({...p, trial_required: 1}, 1024)).toBeNull()
  const plan = checkSpace(p, 1024)!
  expect(plan.blocked).toBe(true)
  expect(spaceSummary('en', plan)).toContain('Upload short by 1 B')
  expect(spaceSummary('en', plan)).toContain('Trial space unknown')
  expect(checkSpace({...p, available_bytes: 2048, trial_required: 2048}, 1024)?.blocked).toBe(false)
})
