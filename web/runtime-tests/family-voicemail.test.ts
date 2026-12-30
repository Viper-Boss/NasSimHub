import { afterEach, expect, it, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import VoicemailPanel from '../src/components/VoicemailPanel.vue'

const {send,confirm}=vi.hoisted(()=>({send:vi.fn(),confirm:vi.fn()}))
vi.mock('../src/api/client',()=>({writeJSON:send}))
vi.mock('../src/state/session',()=>({sessionState:{role:'member',userID:'a',allowedLineIDs:['one']}}))
vi.mock('../src/state/workspace',()=>({bootstrapResource:{data:{lines:[{id:'one'}]}}}))
vi.mock('../src/utils/lineIdentity',()=>({lineDisplayLabel:()=> 'SIM one'}))
vi.mock('../src/state/confirmation',()=>({requestConfirmation:confirm}))
vi.mock('vue-router',()=>({useRoute:()=>({query:{note:'alpha'}})}))

afterEach(()=>{send.mockReset();confirm.mockReset()})

it('opens the notified clip without autoplay, hides routing and confirms deletion',async()=>{
 const metadata={id:'alpha',line:'one',created:1234,expires:4567}
 send.mockResolvedValueOnce({notes:[metadata]})
 const view=mount(VoicemailPanel,{global:{
   plugins:[createI18n({legacy:false,locale:'en-US',fallbackWarn:false,missingWarn:false})],
   stubs:{RouterLink:true,SelectControl:true}
 }})
 try{
  await flushPromises()
  expect(view.get('article.focused').text()).toContain('SIM one')
  expect(view.find('details').exists()).toBe(false)
  expect(view.find('audio').exists()).toBe(false)
  confirm.mockResolvedValueOnce(false)
  await view.get('article .icon-button').trigger('click')
  await flushPromises()
  expect(send).toHaveBeenCalledTimes(1)
  confirm.mockResolvedValueOnce(true)
  send.mockResolvedValueOnce({ok:true}).mockResolvedValueOnce({notes:[]})
  await view.get('article .icon-button').trigger('click')
  await flushPromises()
  expect(send.mock.calls[1]![2]).toEqual({action:'delete',id:'alpha'})
  expect(view.find('article').exists()).toBe(false)
  expect(view.text()).toContain('expired')
 }finally{view.unmount()}
})
