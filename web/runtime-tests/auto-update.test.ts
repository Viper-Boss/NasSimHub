import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { ApiError } from '../src/api/types'

const { request, confirm, submit, push } = vi.hoisted(() => ({ request: vi.fn(), confirm: vi.fn(), submit: vi.fn(), push: vi.fn() }))
vi.mock('../src/api/client', () => ({ fixtureMode: false, writeJSON: request, fetchStickRelease: vi.fn(), submitStickPackage: submit }))
vi.mock('../src/state/confirmation', () => ({ requestConfirmation: confirm }))
vi.mock('vue-router', () => ({ useRouter: () => ({ push }) }))

const settings = { auto: true, p2p: true, channel: 'stable' }
const base = { settings, checking: false, checked: '2026-12-23T00:00:00Z', failed: false, peers: 2, uploaded: 1048576, current: 'v1', native: true, cached_worker: true }
const hub = (phase: string, done = 0) => ({ kind: 'hub', phase, tag: 'v2', done, total: 200, via: 'bt' })
const plugins = () => ({ global: { plugins: [createI18n({ legacy: false, locale: 'zh-CN' })], stubs: { RouterLink: true } } })

beforeEach(() => { vi.useFakeTimers(); vi.resetModules() })
afterEach(() => { vi.useRealTimers(); vi.resetAllMocks() })

it('shows a turning ring while downloading and installs only after the click', async () => {
  let items: unknown[] = []
  request.mockImplementation(async (path: string, _method: string, input: { action: string }) =>
    path === '/api/v1/settings/hub/upgrade' ? { current:'v2', pending: false, job: { status: 'success', tag: 'v2' }, input } : { ...base, items })
  const UpdateButton = (await import('../src/components/UpdateButton.vue')).default
  const view = mount(UpdateButton, plugins())
  try {
    await flushPromises()
    expect(view.find('button').exists()).toBe(false)
    items = [hub('downloading', 50)]
    await vi.advanceTimersByTimeAsync(60000)
    expect(view.get('.update-ring').classes()).toContain('active')
    expect(view.get('button').attributes('aria-label')).toContain('25%')
    const early = view.get('.arc').attributes('stroke-dasharray')
    items = [hub('downloading', 150)]
    await vi.advanceTimersByTimeAsync(1500)
    expect(parseFloat(view.get('.arc').attributes('stroke-dasharray')!)).toBeGreaterThan(parseFloat(early!))
    items = [hub('ready', 200)]
    await vi.advanceTimersByTimeAsync(1500)
    expect(view.get('.update-ring').classes()).not.toContain('active')
    expect(view.text()).toBe('立即升级')
    expect(request.mock.calls.some(call => call[0] === '/api/v1/settings/hub/upgrade')).toBe(false)
    confirm.mockResolvedValueOnce(false)
    await view.get('button').trigger('click')
    await flushPromises()
    expect(request.mock.calls.some(call => call[0] === '/api/v1/settings/hub/upgrade')).toBe(false)
    confirm.mockResolvedValueOnce(true)
    await view.get('button').trigger('click')
    await flushPromises()
    expect(request.mock.calls.filter(call => call[0] === '/api/v1/settings/hub/upgrade').map(call => call[2])).toEqual([{ action: 'install', channel: 'stable', tag: 'v2' }])
    expect(view.get('.update-ring').classes()).toContain('active')
    items = []
    await vi.advanceTimersByTimeAsync(4000)
    expect(view.find('button').exists()).toBe(false)
  } finally { view.unmount() }
})

it('keeps the update available when the gateway refuses to start', async () => {
  const { ApiError: CurrentApiError } = await import('../src/api/types')
  request.mockImplementation(async (path: string) => {
    if (path === '/api/v1/settings/hub/upgrade') throw new CurrentApiError('busy', 409, 'not_ready')
    return { ...base, items: [hub('ready', 200)] }
  })
  confirm.mockResolvedValue(true)
  const UpdateButton = (await import('../src/components/UpdateButton.vue')).default
  const view = mount(UpdateButton, plugins())
  try {
    await flushPromises()
    await view.get('button').trigger('click')
    await flushPromises()
    expect(view.get('button').attributes('title')).toContain('没有通话')
    expect(view.get('.update-ring').classes()).not.toContain('active')
  } finally { view.unmount() }
})

it('updates every outdated stick from the cached package after one confirmation', async () => {
  const versions: Record<string, number> = { a: 200, b: 205, c: 210 }
  let clock = Date.parse('2026-12-23T00:00:00Z')
  const device = (id: string) => ({ id, online: true, in_call: false, registered: true, line_epoch: 1, transport: 'wifi', last_seen: new Date(clock).toISOString(), operator: '',
    policy: {}, diagnostics: { alerts: [] }, resources: { firmware_epoch: versions[id] }, paths: { wifi: { address: '192.168.1.1' + id.charCodeAt(0), certificate: 'ab' } } })
  const cached: Record<string, unknown>[] = []
  request.mockImplementation(async (_path: string, _method: string, input: Record<string, unknown>) => {
    if (input.action === 'list') { clock += 5000; return { devices: Object.keys(versions).map(device) } }
    if (input.action !== 'cached_update') {
      const targets = Object.values(versions).filter(v => v < 210).length
      return { ...base, items: targets ? [{ kind: 'ufi001c', phase: 'ready', epoch: 210, done: 9, total: 9, targets }] : [] }
    }
    cached.push(input)
    const reply = { epoch: 210, manifest_sha256: 'c'.repeat(64), board: 'ufi001c', verified: true, state: 'preview', request_id: 'r' }
    if (!input.manifest) return reply
    versions[input.id as string] = 210
    return { ...reply, state: 'received' }
  })
  confirm.mockResolvedValue(true)
  const Transport = (await import('../src/components/RustSimHubTransport.vue')).default
  const view = mount(Transport, { ...plugins(), props: { lines: [] } })
  try {
    await flushPromises()
    expect(view.get('.lan-update').text()).toContain('2 台棒子可更新')
    expect(view.get('.lan-update').text()).toContain('1.210')
    expect(view.get('.lan-update').text()).toContain('1.200')
    expect(view.get('.lan-update').text()).toContain('1.205')
    expect(view.get('.lan-update button[type="submit"]').attributes('disabled')).toBeDefined()
    for(const box of view.findAll('.lan-update input[type="checkbox"]')) await box.setValue(true)
    const [name, pass] = view.findAll('.update-login input')
    await name!.setValue('owner')
    await pass!.setValue('password1')
    await view.get('.lan-update').trigger('submit')
    await vi.advanceTimersByTimeAsync(120000)
    expect(confirm).toHaveBeenCalledTimes(1)
    expect(cached.map(c => [c.id, c.manifest ? 'submit' : 'preview', c.board])).toEqual([
      ['a', 'preview', ''], ['a', 'submit', 'ufi001c'], ['b', 'preview', ''], ['b', 'submit', 'ufi001c']])
    expect(submit).not.toHaveBeenCalled()
    expect((view.findAll('.update-login input')[1]?.element as HTMLInputElement | undefined)?.value ?? '').toBe('')
  } finally { view.unmount() }
})

it('stops before submitting a cached manifest when trial space is insufficient', async () => {
  const versions: Record<string, number> = { a: 200, b: 205, c: 210 }
  let clock = Date.parse('2026-12-23T00:00:00Z')
  const device = (id: string) => ({ id, online: true, in_call: false, registered: true, line_epoch: 1, transport: 'wifi', last_seen: new Date(clock).toISOString(), operator: '',
    policy: {}, diagnostics: { alerts: [] }, resources: { firmware_epoch: versions[id] }, paths: { wifi: { address: '192.168.1.1' + id.charCodeAt(0), certificate: 'ab' } } })
  const cached: Record<string, unknown>[] = []
  request.mockImplementation(async (_path: string, _method: string, input: Record<string, unknown>) => {
    if (input.action === 'list') { clock += 5000; return { devices: Object.keys(versions).map(device) } }
    if (input.action !== 'cached_update') {
      const targets = Object.values(versions).filter(v => v < 210).length
      return { ...base, items: targets ? [{ kind: 'ufi001c', phase: 'ready', epoch: 210, done: 9, total: 9, targets }] : [] }
    }
    cached.push(input)
    const reply = { epoch: 210, manifest_sha256: 'c'.repeat(64), board: 'ufi001c', verified: true, state: 'preview', request_id: 'r' }
    if (!input.manifest) return {...reply, space:{package_bytes:1024, available_bytes:2048, upload_required:2048, trial_required:2049}}
    versions[input.id as string] = 210
    return { ...reply, state: 'received' }
  })
  confirm.mockResolvedValue(true)
  const Transport = (await import('../src/components/RustSimHubTransport.vue')).default
  const view = mount(Transport, { ...plugins(), props: { lines: [] } })
  try {
    await flushPromises()
    for(const box of view.findAll('.lan-update input[type="checkbox"]')) await box.setValue(true)
    const [name, pass] = view.findAll('.update-login input')
    await name!.setValue('owner')
    await pass!.setValue('password1')
    await view.get('.lan-update').trigger('submit')
    await vi.advanceTimersByTimeAsync(120000)
    expect(confirm).toHaveBeenCalledTimes(1)
    expect(cached).toHaveLength(1)
    expect(cached[0]?.manifest).toBeFalsy()
    expect(view.text()).toContain('试用还差 1 B')
  } finally { view.unmount() }
})

it('stops the LAN batch after an unconfirmed submission', async () => {
  const device = (id: string) => ({ id, online: true, in_call: false, registered: true, line_epoch: 1, transport: 'wifi', last_seen: '2026-12-23T00:00:00Z', operator: '',
    policy: {}, diagnostics: { alerts: [] }, resources: { firmware_epoch: 200 }, paths: { wifi: { address: '192.168.1.2' + id.charCodeAt(0), certificate: 'ab' } } })
  const cached: unknown[] = []
  request.mockImplementation(async (_path: string, _method: string, input: Record<string, unknown>) => {
    if (input.action === 'list') return { devices: ['a', 'b'].map(device) }
    if (input.action !== 'cached_update') return { ...base, items: [{ kind: 'ufi001c', phase: 'ready', epoch: 210, done: 9, total: 9, targets: 2 }] }
    cached.push(input.id)
    if (input.manifest) throw new ApiError('unknown', 409, 'rsh_update_failed')
    return { epoch: 210, manifest_sha256: 'c'.repeat(64), board: 'ufi001c', verified: true, state: 'preview' }
  })
  confirm.mockResolvedValue(true)
  const Transport = (await import('../src/components/RustSimHubTransport.vue')).default
  const view = mount(Transport, { ...plugins(), props: { lines: [] } })
  try {
    await flushPromises()
    expect(view.get('.lan-update button[type="submit"]').attributes('disabled')).toBeDefined()
    for(const box of view.findAll('.lan-update input[type="checkbox"]')) await box.setValue(true)
    const [name, pass] = view.findAll('.update-login input')
    await name!.setValue('owner')
    await pass!.setValue('password1')
    await view.get('.lan-update').trigger('submit')
    await vi.advanceTimersByTimeAsync(20000)
    expect(cached).toEqual(['a', 'a'])
    expect(view.text()).toContain('提交结果尚未确认')
  } finally { view.unmount() }
})

it('shows the two-part NAS number but confirms the exact compatible signed tag', async () => {
  const tag = 'v1.219.0'
  request.mockImplementation(async () => ({ ...base, items:[{ ...hub('ready'), tag }] }))
  confirm.mockResolvedValueOnce(true)
  const view = mount((await import('../src/components/UpdateButton.vue')).default, plugins())
  try {
    await flushPromises()
    expect(view.get('button').attributes('title')).toContain('NasSimHub 1.219')
    expect(view.get('button').attributes('title')).not.toContain('1.219.0')
    await view.get('button').trigger('click')
    await flushPromises()
    expect(confirm.mock.calls[0]?.[0].title).toMatch(/1\.219$/)
    expect(request.mock.calls.filter(c=>c[2].action==='install').map(c=>c[2].tag)).toEqual([tag])
  } finally { view.unmount() }
})

it('never installs a replacement while confirmation is open',async()=>{
 let tag='v2'
 request.mockImplementation(async()=>({...base,items:[{...hub('ready'),tag}]}))
 const {refreshUpdates}=await import('../src/state/autoUpdate')
 confirm.mockImplementationOnce(async()=>{tag='v3';await refreshUpdates();return true})
 const view=mount((await import('../src/components/UpdateButton.vue')).default,plugins())
 try{
  await flushPromises()
  await view.get('button').trigger('click')
  await flushPromises()
  expect(confirm).toHaveBeenCalledOnce()
  expect(request.mock.calls.some(c=>c[2].action==='install')).toBe(false)
 }finally{view.unmount()}
})

it('submits only the selected authorized stick and never sends a password', async () => {
  const manifest = 'd'.repeat(64)
  const calls: Record<string, unknown>[] = []
  let version = 200, time = Date.now()
  request.mockImplementation(async (_url:string, _method:string, input:Record<string,unknown>) => {
    if (input.action === 'list') {
      time += 5000
      return {devices:['a','b'].map((id,index)=>({id, online:true, in_call:false, registered:true,
        update_authorized:id==='b', line_epoch:1, transport:'wifi', last_seen:new Date(time).toISOString(),
        operator:'', policy:{}, diagnostics:{alerts:[]}, resources:{firmware_epoch:index?version:200},
        paths:{wifi:{address:'192.168.1.'+(20+index),certificate:'ab'}}}))}
    }
    if (input.action === 'update_receipt') return {state:'received',epoch:210,request_id:'r',manifest_sha256:manifest,phase:'confirmed'}
    if (input.action !== 'cached_update') return {...base,items:[{kind:'ufi001c',phase:'ready',epoch:210,done:9,total:9,targets:2}]}
    calls.push(input)
    if (input.manifest) version=210
    return {epoch:210,manifest_sha256:manifest,board:'ufi001c',verified:true,state:input.manifest?'received':'preview',request_id:'r'}
  })
  const view=mount((await import('../src/components/RustSimHubTransport.vue')).default,{...plugins(),props:{lines:[]}})
  try {
    await flushPromises()
    await view.findAll('.lan-update input[type="checkbox"]')[1]!.setValue(true)
    expect(view.find('.update-login input').exists()).toBe(false)
    confirm.mockResolvedValueOnce(false)
    await view.get('.lan-update').trigger('submit')
    await flushPromises()
    expect(calls).toHaveLength(0)
    confirm.mockResolvedValueOnce(true)
    await view.get('.lan-update').trigger('submit')
    await vi.advanceTimersByTimeAsync(90000)
    expect(calls.map(c=>[c.id,c.manifest])).toEqual([['b',''],['b',manifest]])
    expect(calls.some(c=>'password' in c || 'username' in c)).toBe(false)
    expect(request.mock.calls.some(c=>c[2].action==='update_receipt'&&c[2].id==='b')).toBe(true)
  } finally { view.unmount() }
})

it.each([0, 503])('routes an uncertain NAS submission (%i) to history without resubmitting', async status => {
  const { ApiError: CurrentApiError } = await import('../src/api/types')
  request.mockImplementation(async (path: string) => {
    if (path === '/api/v1/settings/hub/upgrade') throw new CurrentApiError('lost response', status)
    return { ...base, items: [hub('ready', 200)] }
  })
  confirm.mockResolvedValue(true)
  const view = mount((await import('../src/components/UpdateButton.vue')).default, plugins())
  try {
    await flushPromises()
    await view.get('button').trigger('click')
    await flushPromises()
    expect(view.get('button').attributes('title')).toContain('未确认升级成功')
    expect(view.text()).toContain('查看记录')
    await view.get('button').trigger('click')
    await flushPromises()
    expect(push).toHaveBeenCalledWith('/center/upgrades')
    expect(request.mock.calls.filter(c => c[2].action === 'install')).toHaveLength(1)
  } finally { view.unmount() }
})
