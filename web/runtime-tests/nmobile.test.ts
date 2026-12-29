import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import Chat from '../src/views/NMobileChatView.vue'

vi.mock('../src/state/session',()=>({sessionState:{status:'authenticated', userID:'chat-owner', role:'admin', allowedLineIDs:[]}}))

const {send, snapshot, get, preferences}=vi.hoisted(()=>({preferences:vi.fn(),send:vi.fn(),snapshot:vi.fn(),get:vi.fn()}))
vi.mock('../src/api/chatSnapshot',()=>({getChatSnapshot:snapshot}))
vi.mock('vue-router',()=>({useRoute:()=>({query:{}})}))
vi.mock('../src/api/client',()=>({
  fixtureMode:false,writeJSON:preferences,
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
beforeEach(()=>{preferences.mockResolvedValue({revision:'r1',threads:[]}); snapshot.mockResolvedValue({revision:'1',messages})})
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

it('restores pinned threads and saves only text changes against the loaded revision',async()=>{
 preferences.mockResolvedValueOnce({revision:'r0',threads:[{peer:b,pinned:true,draft:'stored'}]})
 const v=render()
 await flushPromises()
 await v.get('.nmo__thread').trigger('click')
 expect(v.get('textarea').element.value).toBe('stored')
 await v.get('textarea').setValue('changed')
 v.unmount()
 expect(preferences).toHaveBeenLastCalledWith('/api/v1/nkn/chat/preferences','POST',{action:'save',revision:'r0',threads:[{peer:b,pinned:true,draft:'changed'}]},200)
})

it('does not overwrite an unreadable remote snapshot',async()=>{
 preferences.mockRejectedValueOnce(new Error('offline'))
 const v=render()
 await flushPromises()
 await v.get('.nmo__thread').trigger('click')
 await v.get('textarea').setValue('keep locally')
 expect(v.get('[role=alert]').text()).toContain('未同步')
 v.unmount()
 expect(preferences).toHaveBeenCalledTimes(1)
})

it('resolves a private notification after reconnect without replaying a message',async()=>{
 const {account,chatJump}=await import('../src/components/daily/api')
 chatJump.value={scope:account.value,peer:'',id:'opaque',at:0,term:''}
 snapshot.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce({revision:'2',messages:[messages[0],{...messages[1],notice_id:'opaque'}]})
 const v=render()
 try{
  await flushPromises()
  window.dispatchEvent(new Event('online'))
  await flushPromises()
  expect(chatJump.value).toBeNull()
  expect(v.get('.nmo__window').text()).toContain('two')
  expect(v.get('.nmo__window').text()).not.toContain('one')
  expect(send).not.toHaveBeenCalled()
 }finally{v.unmount()}
})

it('waits for attachment encoding, then hands the quoted message and bytes to the chat API together',async()=>{
 const v=render()
 try{
  await flushPromises()
  await v.get('.nmo__thread').trigger('click')
  await v.get('[aria-label="引用"]').trigger('click')
  const picker=v.get('.nmo__compose input[type=file]')
  let done!:(data:ArrayBuffer)=>void
  Object.defineProperty(picker.element,'files',{value:[{name:'file.bin',size:3,arrayBuffer:()=>new Promise(resolve=>{done=resolve})}]})
  await picker.trigger('change')
  expect(v.get('.nmo__compose .main').attributes('disabled')).toBeDefined()
  done(new Uint8Array([1,2,3]).buffer)
  await flushPromises()
  send.mockResolvedValueOnce({id:'sent',status:'queued'})
  await v.get('.nmo__compose .main').trigger('click')
  await flushPromises()
  expect(send).toHaveBeenCalledWith(a,'> one',{name:'file.bin',data:'AQID'})
 }finally{v.unmount()}
})
