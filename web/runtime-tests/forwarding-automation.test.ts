import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { flushPromises, mount, enableAutoUnmount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import messages from '../src/i18n/locales/zh-CN'
import ForwardingAutomation from '../src/components/settings/ForwardingAutomation.vue'
import { get, writeJSON, type ForwarderChannel } from '../src/api/client'
import { ApiError } from '../src/api/types'
import { previewPlan, type Policy } from '../src/api/forwarding'

vi.mock('../src/api/client', () => ({ fixtureMode: false, API_ROOT: '/api/v1', get: vi.fn(), writeJSON: vi.fn() }))
vi.mock('../src/state/workspace', () => ({ bootstrapResource: { data: { lines: [] } }, lineKey: vi.fn(), lineLabel: vi.fn() }))
enableAutoUnmount(afterEach)

const channel: ForwarderChannel = { id: 'a', name: '主渠道', type: 'webhook', enabled: true, events: ['sms'], config: {} }
const channels = [channel, { ...channel, id:'b', name:'备用' }]
const policy: Policy = { revision: 5, ttl_minutes: 120, unmatched: 'drop', rules: [
  { name: '脱敏', enabled: true, line_id: '', sender: '10086', keyword: 'OTP', category: 'otp', priority: true, action: 'masked', target: 'a', backup: 'b' }
]}
const sample = { line_id: '', sender:'10086', content:'验证码 342112 otp' }
const base = '/api/v1/settings/homesim/forwarders/'
const report = { running: true, durable: true, overflows: 0, rows: [
  { id: '1', created: 1234, expires: 5678, target: 'a', attempts: 1, category: 'normal', action: 'notice', state: 'unknown', reason:'interrupted', can_retry: true },
  { id: '2', created: 1234, expires: 5678, target: 'a', attempts: 1, category: 'normal', action: 'notice', state: 'sent', can_retry: false },
  { id: '3', created: 1234, expires: 5678, target: 'b', failed_primary: 'a', backup_used: true, attempts: 2, category: 'normal', action: 'notice', state: 'sent', can_retry: false }
] }
beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(get).mockImplementation(async path => structuredClone(path.endsWith('policy') ? policy : report))
})

async function panel(page: 'rules' | 'history') {
  const wrapper = mount(ForwardingAutomation, {
    props: { page, channels, loaded: true },
    global: { plugins: [createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': messages } })] }
  })
  await flushPromises()
  return wrapper
}

it('applies ordered filters and legacy fanout in disconnected mode', () => {
  expect(previewPlan(policy, sample, channels)).toMatchObject({rule:1, category:'otp', action:'masked',targets:['a'],backup:'b',ttl_minutes:5,priority:true})
  expect(previewPlan(policy, {...sample, sender:'other'}, channels).action).toBe('drop')
  expect(previewPlan({ ...policy, unmatched:'all',rules:[] },sample,channels).targets).toEqual(['a','b'])
  expect(previewPlan(policy,sample,channels.slice(1)).targets).toEqual(['b'])
  expect(previewPlan(policy,sample,[]).action).toBe('unavailable')
})

it('evaluates a draft without saving it and clears the result when the sample changes', async () => {
  const wrapper=await panel('rules')
  expect(writeJSON).not.toHaveBeenCalled()
  vi.mocked(writeJSON).mockResolvedValueOnce(previewPlan(policy,sample,channels))
  await wrapper.get('textarea').setValue(sample.content)
  await wrapper.get('.simulate').trigger('click')
  await flushPromises()
  expect(vi.mocked(writeJSON).mock.calls[0]?.[0]).toBe(base+'simulate')
  expect(vi.mocked(writeJSON).mock.calls[0]?.[2]).toMatchObject({ policy, content:sample.content })
  expect(wrapper.get('.result').text()).toContain('脱敏转发')
  await wrapper.get('textarea').setValue('new sample')
  expect(wrapper.find('.result').exists()).toBe(false)
  expect(writeJSON).toHaveBeenCalledTimes(1)
})

it('does not silently overwrite rules after a stale revision',async () => {
  const wrapper=await panel('rules')
  vi.mocked(writeJSON).mockRejectedValueOnce(new ApiError('conflict',409))
  await wrapper.get('input[type=number]').setValue(60)
  await wrapper.get('.primary-button').trigger('click')
  await flushPromises()
  expect(wrapper.get('input[type=number]').element).toHaveProperty('value','60')
  expect(wrapper.get('.primary-button').attributes('disabled')).toBeDefined()
  expect(vi.mocked(writeJSON).mock.calls[0]?.[2]).toMatchObject({ revision:5, ttl_minutes:60 })
})

it('counts failed primaries, excludes unknown results and never probes channels automatically',async () => {
  const wrapper=await panel('history')
  expect(get).toHaveBeenCalledWith(base+'history')
  expect(wrapper.text()).toContain('50%')
  expect(wrapper.text()).toContain('100%')
  await wrapper.findAll('button').find(button=>button.text()==='前往测试')!.trigger('click')
  expect(wrapper.emitted('test')).toEqual([['a']])
  expect(writeJSON).not.toHaveBeenCalled()
  await wrapper.findAll('button').find(button=>button.text()==='重新投递')!.trigger('click')
  expect(writeJSON).not.toHaveBeenCalled()
  vi.mocked(writeJSON).mockResolvedValueOnce({...report,rows:[]})
  await wrapper.findAll('button').find(button=>button.text()==='确认重新投递')!.trigger('click')
  await flushPromises()
  expect(writeJSON).toHaveBeenCalledWith(base+'history','POST',{id:'1',attempts:1},200)
  expect(writeJSON).toHaveBeenCalledTimes(1)
})
