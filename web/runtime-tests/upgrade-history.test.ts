import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import UpgradeHistory from '../src/components/UpgradeHistory.vue'

const { get } = vi.hoisted(() => ({get: vi.fn()}))
vi.mock('../src/api/client', () => ({API_ROOT:'/api/v1',fixtureMode:false,get}))
const show = (locale='zh-CN') => mount(UpgradeHistory,{global:{plugins:[createI18n({legacy:false,locale})]}})
const stick = {id:'a', source:'cached', device:'abcdef12', from:'218', to:'219', status:'received', started:1700000000000}
const nas = {id:'b', source:'native', from:'v1.0.0', to:'v1.1.0-rc.1', status:'rollback', reason:'trial', started:1700000000000, finished:1700000061000}
beforeEach(()=>vi.useFakeTimers())
afterEach(()=>{vi.useRealTimers();vi.resetAllMocks()})

it('keeps delivery separate from success, filters by device and outcome, and stops polling on close',async()=>{
  get.mockResolvedValueOnce({items:[stick,nas],persistent:true})
    .mockResolvedValue({items:[{...stick,status:'confirmed',finished:1700000070000},nas],persistent:true})
  const view=show()
  try {
    await flushPromises()
    expect(get).toHaveBeenCalledWith('/api/v1/settings/hub/upgrade-history')
    expect(view.text()).toContain('设备已收到')
    expect(view.text()).not.toContain('设备已确认')
    expect(view.text()).toContain('1.219')
    expect(view.text()).toContain('1 分 1 秒')
    const filters=view.findAll('.filters button')
    await filters[3].trigger('click')
    expect(view.findAll('article')).toHaveLength(1)
    expect(view.text()).toContain('已回退')
    await filters[2].trigger('click')
    expect(view.text()).not.toContain('已回退')
    await vi.advanceTimersByTimeAsync(10000)
    expect(view.text()).toContain('设备已确认')
    await filters[1].trigger('click')
    expect(view.text()).not.toContain('abcdef12')
  } finally { view.unmount() }
  await vi.advanceTimersByTimeAsync(120000)
  expect(get).toHaveBeenCalledTimes(2)
})

it('preserves the last snapshot on failure and warns about storage',async()=>{
  get.mockResolvedValueOnce({items:[nas],persistent:false}).mockRejectedValue(new Error('private details'))
  const view=show('en-US')
  try {
    await flushPromises()
    expect(view.text()).toContain('History cannot be saved')
    await view.get('button').trigger('click')
    await flushPromises()
    expect(view.text()).toContain('Could not load')
    expect(view.text()).toContain('Rolled back')
    expect(view.text()).not.toContain('private details')
  } finally {view.unmount()}
})
