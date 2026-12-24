import { afterEach, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { publishedStick, compareVersions } from '../src/state/fleetVersions'
import AutoUpdateCard from '../src/components/AutoUpdateCard.vue'

const { request } = vi.hoisted(() => ({ request: vi.fn() }))
vi.mock('../src/api/client', () => ({ fixtureMode: false, writeJSON: request }))
vi.mock('../src/state/workspace', () => ({ bootstrapResource: {data: null}, lineLabel: vi.fn() }))
vi.mock('../src/state/confirmation', () => ({ requestConfirmation: vi.fn() }))

const a = {kind:'ufi001c', tag:'r221', epoch:221}
const b = {...a,kind:'ufi003-v02'}
const hub = {kind:'hub',tag:'v1.220.0',notes:'<img src=x onerror=alert(1)>'}
afterEach(() => vi.resetAllMocks())

it('compares native tags, pre-releases and unknown versions without downgrade offers', () => {
  expect(compareVersions('v1.220.0-rc.9', hub)).toBe('available')
  expect(compareVersions('v1.221.0-beta.1', hub)).toBe('ahead')
  expect(compareVersions('1.220', hub)).toBe('current')
  expect(compareVersions('development', hub)).toBe('manual')
  expect(compareVersions(0, a)).toBe('manual')
  expect(compareVersions(222, a)).toBe('ahead')
  expect(compareVersions(219)).toBe('unchecked')
})
it('does not guess a board unless all supported kinds share a release', () => {
  expect(publishedStick([a,b])?.epoch).toBe(221)
  expect(publishedStick([a])).toBeUndefined()
  expect(publishedStick([a,{...b,epoch:222}])).toBeUndefined()
  expect(publishedStick([a,b], 'unrecognized')).toBeUndefined()
  expect(publishedStick([a,b], b.kind)).toBe(b)
})
it('checks the gateway and paired sticks together, rendering text and real download counters only', async () => {
  const devices = [
    {id:'demo1',online:false,resources:{firmware_epoch:219}},
    {id:'demo2',online:true,in_call:true,resources:{build_epoch:221}}
  ]
  request.mockImplementation(async (_path, _method, input) => input.action==='list' ? { devices } : {
    settings:{channel:'stable'},checking:false,checked:'2026-12-23T01:00:00Z',current:'v1.220.0',
    latest:[a,b,hub], boards:{demo2:b.kind}, items:[{...a,phase:'downloading',done:300,total:500}]
  })
  const view = mount(AutoUpdateCard, {global:{plugins:[createI18n({legacy:false,locale:'zh-CN'})],stubs:{RouterLink:true}}})
  try {
    await flushPromises()
    expect(view.findAll('.version-row')).toHaveLength(3)
    expect(view.text()).toContain('板型待核验')
    expect(view.text()).toContain('离线')
    expect(view.text()).toContain('通话中')
    expect(view.find('img').exists()).toBe(false)
    expect(view.text()).toContain(hub.notes)
    expect(view.get('progress').element.position).toBe(0.6)
    request.mockClear()
    await view.get('button').trigger('click')
    await flushPromises()
    expect(request.mock.calls.map(c=>c[2].action).sort()).toEqual(['check','list'])
  } finally { view.unmount() }
})
