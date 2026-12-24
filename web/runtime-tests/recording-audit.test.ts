import { it, expect, afterEach, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import type { RecordingEntry } from '../src/api/types'
import { sessionState } from '../src/state/session'
import { auditOgg, checkRecording, recordingStatus } from '../src/utils/recordingAudit'
import RecordingAudit from '../src/components/RecordingAudit.vue'
import RecordingPlayer from '../src/components/RecordingPlayer.vue'

vi.mock('../src/state/session',async()=>{
  const {reactive} = await import('vue')
  return {sessionState:reactive({status:'authenticated',userID:'a',role:'member',allowedLineIDs:['test']})}
})
enableAutoUnmount(afterEach)
afterEach(()=>vi.unstubAllGlobals())
const global = {plugins:[createI18n({legacy:false, locale:'zh-CN',missingWarn:false,fallbackWarn:false})]}
const recording = {
  id:'one',call_id:'call',call:{id:'call',line_id:'test'},status:'ready',segment_index:1,playable:true,
  size_bytes:10,duration_seconds:15,download_url:'/api/v1/calls/call/recordings/one/download'
} as RecordingEntry

// Structural test data only, no decodable audio.
function page(n:number,flag:number,payload:string,samples=0) {
  const data = new Uint8Array(28+payload.length)
  const view = new DataView(data.buffer)
  view.setUint32(0,0x4f676753)
  data[5]=flag
  view.setUint32(6,samples,true)
  view.setUint32(18,n,true)
  data[26]=1
  data[27]=payload.length
  data.set(new TextEncoder().encode(payload),28)
  let crc=0
  for(const b of data) {
    crc ^= b<<24
    for(let i=0;i<8;i++) crc=(crc<<1)^((crc&0x80000000)?0x04c11db7:0)
  }
  view.setUint32(22,crc,true)
  return data
}
const headers = [...page(0,2,'OpusHead'.padEnd(19)),...page(1,0,'OpusTags'.padEnd(16))]
const bytes = new Uint8Array([...headers,...page(2,4,'x',480)])
it('checks page CRC, page order, end marker, duration and empty files without treating 10 ms as empty',()=>{
  expect(auditOgg(bytes,0)).toEqual({code:'ok',seconds:0.01})
  expect(auditOgg(bytes,15).code).toBe('time')
  expect(auditOgg(bytes.slice(0,-1),0).code).toBe('truncated')
  expect(auditOgg(new Uint8Array(headers),0).code).toBe('empty')
  expect(auditOgg(new Uint8Array([...headers,...page(2,0,'x',480)]),0).code).toBe('truncated')
  expect(auditOgg(new Uint8Array([...headers,...page(3,4,'x',480)]),0).code).toBe('invalid')
  const altered=bytes.slice()
  altered[altered.length-1]^=1
  expect(auditOgg(altered,0).code).toBe('invalid')
})
it('distinguishes pending, partial, failed and empty segments and refuses external or oversized files',async()=>{
  expect(recordingStatus({...recording,status:'recording',size_bytes:0})).toBe('waiting')
  expect(recordingStatus({...recording,status:'failed',size_bytes:0})).toBe('failed')
  expect(recordingStatus({...recording,failure_code:'media_unavailable'})).toBe('partial')
  expect(recordingStatus({...recording,size_bytes:0})).toBe('empty')
  const fetch=vi.fn()
  vi.stubGlobal('fetch',fetch)
  const signal = new AbortController().signal
  expect(await checkRecording({...recording,download_url:'https://example.invalid'},signal)).toEqual({code:'notRead'})
  expect(await checkRecording({...recording,size_bytes:12*1024*1024+1},signal)).toEqual({code:'large'})
  expect(fetch).not.toHaveBeenCalled()
})
it('checks on request, fails closed on size and access errors, and cancels on line changes',async()=>{
  const response=()=>new Response(bytes,{headers:{'content-type':'audio/ogg'}})
  const fetch=vi.fn().mockResolvedValueOnce(response()).mockResolvedValueOnce(new Response('',{status:403}))
    .mockResolvedValueOnce(response())
  vi.stubGlobal('fetch',fetch)
  const wrapper=mount(RecordingAudit,{props:{recording},global})
  expect(fetch).not.toHaveBeenCalled()
  await wrapper.get('button').trigger('click')
  await flushPromises()
  expect(wrapper.text()).toContain('文件大小与记录不符')
  await wrapper.get('button').trigger('click')
  await flushPromises()
  expect(wrapper.text()).toContain('未能检查文件')
  await wrapper.setProps({recording:{...recording,size_bytes:bytes.length,duration_seconds:0}})
  await wrapper.get('button').trigger('click')
  await flushPromises()
  expect(wrapper.text()).toContain('文件时长 0.01 s')
  let finish!:(r:Response)=>void
  fetch.mockImplementationOnce(()=>new Promise(resolve=>{finish=resolve}))
  await wrapper.get('button').trigger('click')
  const options=fetch.mock.calls.at(-1)![1]
  expect(options).toMatchObject({mode:'same-origin',redirect:'error',cache:'no-store'})
  Object.assign(sessionState,{allowedLineIDs:[]})
  expect(options.signal.aborted).toBe(true)
  finish(response())
  await flushPromises()
  expect(wrapper.text()).toBe('')
})
it('flags a 7 s end for a 15 s segment without reporting normal pauses and seeks',async()=>{
  const wrapper=mount(RecordingPlayer,{props:{src:'/test',expectedSeconds:15},global})
  const player=wrapper.get('audio')
  player.element.currentTime=7
  await player.trigger('pause')
  expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  await player.trigger('ended')
  expect(wrapper.text()).toContain('播放提前结束 · 0:07 / 0:15')
  await player.trigger('play')
  player.element.currentTime=14.92
  await player.trigger('ended')
  expect(wrapper.find('[role="alert"]').exists()).toBe(false)
})
