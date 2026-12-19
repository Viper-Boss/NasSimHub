import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { ref } from 'vue'
import { createI18n } from 'vue-i18n'
import messages from '../src/i18n/locales/zh-CN'
import GatewayOverview from '../src/components/GatewayOverview.vue'

const { fetchPeers, session, host } = vi.hoisted(() => ({
  fetchPeers: vi.fn(),
  session: {role:'admin'},
  host: {available:true,history:[],metrics:{
    cpu_usage_percent: 0, memory_total_bytes: 512*1024**2, memory_available_bytes:128*1024**2,
    memory_used_percent:75, flash_used_percent:38, host_uptime_seconds:7500
  }}
}))
vi.mock('../src/api/client',()=>({ getNKNNetworkPeers: fetchPeers }))
vi.mock('../src/state/systemMetrics',()=>({systemMetricsState:host, modemInterface:()=>null}))
vi.mock('../src/state/session',()=>({sessionState:session}))
vi.mock('../src/components/OrbitalEarth.vue',()=>({default:{template:'<canvas/>'}}))

function panel(){
  return mount(GatewayOverview,{global:{
    plugins:[createI18n({legacy:false,locale:'zh-CN',messages:{'zh-CN':messages}})],
    provide:{hubNetwork:ref({settings:{enabled:true},runtime:{state:'active'}})},
    stubs:{RouterLink:{template:'<a><slot/></a>'}}
  }})
}
beforeEach(()=>{
  session.role='admin'
  host.available=true
  fetchPeers.mockReset()
})
afterEach(()=>{vi.useRealTimers()})

it('requests just the summary and keeps known counts through an outage until a retry succeeds',async()=>{
  vi.useFakeTimers({toFake:['setTimeout','clearTimeout','setInterval','clearInterval']})
  fetchPeers.mockResolvedValueOnce({active_24h:2,active_month:5,active_90d:8})
    .mockRejectedValueOnce(new Error('timeout'))
    .mockResolvedValueOnce({active_24h:0,active_month:6,active_90d:9})
  const wrapper=panel()
  await flushPromises()
  expect(fetchPeers).toHaveBeenCalledWith('summary')
  const counts=()=>wrapper.findAll('.counts b').map(e=>e.text())
  await wrapper.get('.orbit-card button').trigger('click')
  await flushPromises()
  expect(counts()).toEqual(['2','5','8'])
  await vi.advanceTimersByTimeAsync(10000)
  expect(counts()).toEqual(['0','6','9'])
  wrapper.unmount()
})

it('distinguishes missing windows and zero, shows used and total capacity, and stops polling when closed',async()=>{
  vi.useFakeTimers({toFake:['setInterval','clearInterval']})
  fetchPeers.mockResolvedValue({active_24h:0,active_month:null,active_90d:70})
  const wrapper=panel()
  await flushPromises()
  expect(wrapper.findAll('.counts b').map(e=>e.text())).toEqual(['0','—','70'])
  expect(wrapper.get('.meters').text()).toContain('384 / 512 MB')
  expect(wrapper.get('.throughput').text()).not.toContain('0 B/s')
  await vi.advanceTimersByTimeAsync(120000)
  expect(fetchPeers).toHaveBeenCalledTimes(2)
  wrapper.unmount()
  await vi.advanceTimersByTimeAsync(120000)
  expect(fetchPeers).toHaveBeenCalledTimes(2)
})
it('shows unavailable rather than stale metrics, and lets the user retry a failed network request',async()=>{
  host.available=false
  fetchPeers.mockRejectedValueOnce(new Error('offline')).mockResolvedValue({active_24h:4})
  const wrapper=panel()
  await flushPromises()
  expect(wrapper.findAll('.meters b').map(e=>e.text())).toEqual(['—','—','—'])
  expect(wrapper.findAll('.counts b').map(e=>e.text())).toEqual(['—','—','—'])
  await wrapper.get('.orbit-card button').trigger('click')
  await flushPromises()
  expect(wrapper.get('.counts b').text()).toBe('4')
  wrapper.unmount()
})
it('does not request administrator-only NKN information as a member',async()=>{
  session.role='member'
  const wrapper=panel()
  await flushPromises()
  expect(fetchPeers).not.toHaveBeenCalled()
  expect(wrapper.find('.counts').exists()).toBe(false)
  wrapper.unmount()
})

it('uses host counters with absent modem readings and distinguishes idle from unknown', async()=>{
  fetchPeers.mockResolvedValue({})
  host.available=false
  const sample={cpu_usage_percent:0,cores:4,memory_total_bytes:1024,memory_available_bytes:512,memory_used_percent:50,flash_total_bytes:4096,flash_free_bytes:1024,flash_used_percent:75,host_uptime_seconds:7200}
  Object.assign(host.metrics,{host:sample})
  try {
    const view=panel()
    await flushPromises()
    expect(view.findAll('.meters b').map(x=>x.text())).toEqual(['0%','50%','75%'])
    view.unmount()
    Object.assign(sample,{cpu_usage_percent:null,flash_total_bytes:0,flash_used_percent:0})
    const missing=panel()
    expect(missing.findAll('.meters b').map(x=>x.text())).toEqual(['—','50%','—'])
    missing.unmount()
  } finally { Reflect.deleteProperty(host.metrics,'host') }
})
