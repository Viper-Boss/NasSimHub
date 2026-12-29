import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import Chat from '../src/views/NMobileChatView.vue'

vi.mock('../src/state/session',()=>({sessionState:{status:'authenticated', userID:'chat-owner', role:'admin', allowedLineIDs:[]}}))

const {send, snapshot, get}=vi.hoisted(()=>({send:vi.fn(),snapshot:vi.fn(),get:vi.fn()}))
vi.mock('../src/api/chatSnapshot',()=>({getChatSnapshot:snapshot}))
vi.mock('vue-router',()=>({useRoute:()=>({query:{}})}))
vi.mock('../src/api/client',()=>({
  fixtureMode:false,
  get,
  gateway:{listContacts:async()=>({items:[]})},
  getNKNChatPeerNotes:async()=>[],
  getNKNSettings:async()=>({status:{state:'connected',address:'me.'+'e'.repeat(64)}}),
  sendNKNChatMessage:send,
  clearNKNChatMessages:vi.fn()
}))
const a='alpha.'+'a'.repeat(64),b='beta.'+'b'.repeat(64)
const messages=[
 {ts:1000,id:'shared',text:'one',dir:'in',peer:a},
 {ts:999,id:'shared',text:'two',dir:'in',peer:b}
]
function render(){
 return mount(Chat,{global:{plugins:[createI18n({legacy:false,locale:'zh-CN',missingWarn:false,fallbackWarn:false})]}})
}
beforeEach(()=>{snapshot.mockResolvedValue({revision:'1',messages})})
afterEach(()=>{vi.resetAllMocks()})

it('keeps drafts local to the recipient and ignores IME confirmation',async()=>{
 const v=render()
 try{
  await flushPromises()
  const rows=v.findAll('.nmo__thread')
  await rows[0]!.trigger('click')
  await v.get('textarea').setValue('only A')
  await v.get('textarea').trigger('keydown',{key:'Enter',isComposing:true})
  expect(send).not.toHaveBeenCalled()
  await rows[1]!.trigger('click')
  expect(v.get('textarea').element.value).toBe('')
  expect(v.get('.nmo__window').text()).not.toContain('one')
  await rows[0]!.trigger('click')
  expect(v.get('textarea').element.value).toBe('only A')
  await v.get('textarea').setValue('界'.repeat(667))
  expect(v.get('.nmo__compose button').attributes('disabled')).toBeDefined()
 }finally{v.unmount()}
})

it('validates an address, opens an empty peer and keeps failed sends unconfirmed',async()=>{
 const v=render()
 try{
  await flushPromises()
  const peer=v.get('#nmobile-peer')
  await peer.setValue('me.'+'e'.repeat(64))
  expect(v.get('.start button').attributes('disabled')).toBeDefined()
  await peer.setValue('new.'+'d'.repeat(64))
  await v.get('.start').trigger('submit')
  expect(v.findAll('.nmo__row')).toHaveLength(0)
  send.mockRejectedValueOnce(new Error('timeout'))
  await v.get('textarea').setValue('uncertain')
  await v.get('.nmo__compose button').trigger('click')
  await flushPromises()
  expect(v.find('.nmo__ticks').exists()).toBe(false)
  expect(v.get('.problem').text()).toContain('发送未确认')
  await v.get('.problem button').trigger('click')
  expect(v.get('textarea').element.value).toBe('uncertain')
  expect(send).toHaveBeenCalledTimes(1)
 }finally{v.unmount()}
})

it('refreshes late receipts and peer clears without appending duplicate rows',async()=>{
 const v=render()
 try{
  await flushPromises()
  await v.get('.nmo__thread').trigger('click')
  snapshot.mockResolvedValueOnce({revision:'2',messages:[{...messages[0],dir:'out',status:'delivered'}]})
  await v.get('.tools .icon').trigger('click')
  await flushPromises()
  expect(v.findAll('.nmo__thread')).toHaveLength(1)
  expect(v.find('.is-delivered').exists()).toBe(true)
 }finally{v.unmount()}
})

it('keeps queued media unconfirmed and only loads inert file data after an explicit action',async()=>{
 const file={ref:'a'.repeat(32),mime:'application/octet-stream',size:20,name:'unsafe.html'}
 snapshot.mockResolvedValue({revision:'2',messages:[{...messages[0],dir:'out',status:'queued',file}]})
 const v=render()
 try{
  await flushPromises()
  await v.get('.nmo__thread').trigger('click')
  expect(v.get('.nmo__ticks').text()).toBeTruthy()
  expect(v.find('.is-delivered').exists()).toBe(false)
  expect(v.get('.nmo__msg .attachment').text()).toContain(file.name)
  expect(v.find('.attachment img,.attachment audio').exists()).toBe(false)
  expect(get).not.toHaveBeenCalled()
  get.mockRejectedValueOnce(new Error('missing'))
  await v.get('.nmo__msg .attachment button').trigger('click')
  await flushPromises()
  expect(get).toHaveBeenCalledWith('/api/v1/nkn/chat/messages?attachment='+file.ref)
  expect(v.find('.attachment [role="alert"]').exists()).toBe(true)
 }finally{v.unmount()}
})
