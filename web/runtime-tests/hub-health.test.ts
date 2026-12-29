import { afterEach, expect, it, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import HubSystemTrends from '../src/components/HubSystemTrends.vue'
import HubSpaceManager from '../src/components/HubSpaceManager.vue'

const {send,confirm}=vi.hoisted(()=>({send:vi.fn(),confirm:vi.fn()}))
vi.mock('../src/api/client',()=>({API_ROOT:'/api/v1',writeJSON:send}))
vi.mock('../src/state/confirmation',()=>({requestConfirmation:confirm}))
const global={plugins:[createI18n({legacy:false,locale:'en-US'})]}
afterEach(()=>{send.mockReset();confirm.mockReset()})

it('distinguishes missing and zero samples and allows historical inspection',async()=>{
  const base={at:1000,temp:42,agent:true,nkn:'on',dht:'disabled',bluetooth:'',peers:0,lines:0,signals:{},disk:0,ram:45,cpu:0,databaseMs:2}
  const view=mount(HubSystemTrends,{global,props:{enabled:true,samples:[base,{...base,at:2000,cpu:null,databaseMs:null,issues:{cpu:'counter',databaseMs:'timeout'}}]}})
  expect(view.text()).toContain('Probe timed out')
  expect(view.text()).toContain('No valid CPU counter')
  await view.get('input').setValue('0')
  expect(view.text()).toContain('2.00 ms')
  expect(view.text()).not.toContain('Probe timed out')
  expect(view.text()).toContain('0.0%')
  view.unmount()
})

it('never requests cleanup before a preview and explicit confirmation',async()=>{
  const view=mount(HubSpaceManager,{global,props:{clipDays:30,logDays:5,dirty:false,disabled:false,revision:1}})
  const receipt={token:'private-token',expires:Date.now()+60_000,logs:2,clips:1,bytes:62,protected:3,unavailable:1,more:false,failed:0}
  expect(view.findAll('button')).toHaveLength(1)
  send.mockResolvedValueOnce(receipt)
  await view.get('button').trigger('click')
  await flushPromises()
  expect(send.mock.calls[0]?.[2]).toEqual({action:'space-preview'})
  expect(view.text()).toContain('Favorites or protected 3')
  expect(view.html()).not.toContain('private-token')
  confirm.mockResolvedValueOnce(false)
  await view.get('.report button').trigger('click')
  await flushPromises()
  expect(send).toHaveBeenCalledTimes(1)
  confirm.mockResolvedValueOnce(true)
  send.mockResolvedValueOnce({...receipt,token:undefined,failed:1,clips:0,bytes:0})
  await view.get('.report button').trigger('click')
  await flushPromises()
  expect(send.mock.calls[1]?.[2]).toEqual({action:'space-clean',name:'private-token',confirm:true})
  expect(view.text()).toContain('Unconfirmed')
  expect(view.find('.report button').exists()).toBe(false)
  await view.setProps({dirty:true})
  expect(view.find('.report').exists()).toBe(false)
  expect(view.get('button').attributes('disabled')).toBeDefined()
  view.unmount()
})
