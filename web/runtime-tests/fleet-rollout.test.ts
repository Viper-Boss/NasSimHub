import { expect, it, vi, afterEach } from 'vitest'
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import FleetRollout from '../src/components/FleetRollout.vue'

const call = vi.hoisted(() => vi.fn())
vi.mock('../src/api/client', () => ({ writeJSON: call }))
const devices = ['A','B','C','D'].map(id => ({ id, name: 'SIM ' + id, online: true, authorized: id !== 'C' }))
function open() {
  return mount(FleetRollout, { props:{ devices }, global:{ plugins:[createI18n({ legacy:false, locale:'zh-CN', messages:{} })] } })
}
afterEach(() => { call.mockReset(); vi.useRealTimers() })
it('stores only the selected order and respects delegated access', async () => {
  call.mockResolvedValueOnce({ revision:1, ids:null, stage:'off', index:0 })
  const view = open()
  await flushPromises()
  const controls = view.findAll('input')
  expect(controls[2]!.attributes('disabled')).toBeDefined()
  await controls[0]!.setValue(true)
  await controls[3]!.setValue(true)
  await view.get('.unit button').trigger('click')
  expect(view.findAll('.unit')[3]!.text()).toContain('首台验证')
  call.mockResolvedValueOnce({ revision:2, ids:['D','A'], stage:'waiting', index:0 })
  await view.get('.primary').trigger('click')
  await flushPromises()
  expect(call.mock.calls[1]![2]).toEqual({action:'rollout_save',rollout:{revision:1,ids:['D','A'],acknowledge:false}})
  expect(view.text()).toContain('等待稳定版')
  view.unmount()
})
it('shows a background observation and permits pausing but no device edits', async () => {
  const current = { revision:3, ids:['A','B'], queue:['B'], stage:'observe', index:0, epoch:227 }
  call.mockResolvedValueOnce(current)
  const view = open()
  await flushPromises()
  expect(view.text()).toContain('确认版本与网络注册')
  expect(view.findAll('input').every(x => x.attributes('disabled') !== undefined)).toBe(true)
  call.mockResolvedValueOnce({...current,revision:4,stage:'paused',reason:'operator'})
  await view.findAll('button').find(b => b.text()==='暂停后续安装')!.trigger('click')
  await flushPromises()
  expect(call.mock.calls[1]![2].action).toBe('rollout_pause')
  expect(view.get('.primary').attributes('disabled')).toBeDefined()
  view.unmount()
})
