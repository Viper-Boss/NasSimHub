import { afterEach, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import PhoneControls from '../src/components/PhoneControls.vue'
import type { CallSession } from '../src/api/types'
import { callState, requestActiveCallRefresh } from '../src/state/call'
import { writeJSON } from '../src/api/client'

vi.mock('../src/api/client',()=>({writeJSON:vi.fn()}))
vi.mock('../src/state/call',()=>({callState:{busy:false,session:null,sessions:[]},requestActiveCallRefresh:vi.fn()}))
vi.mock('../src/state/workspace',()=>({lineForKey:()=>null,lineLabel:()=>''}))
const send=vi.mocked(writeJSON)
function make(id:string,line:string,held=false):CallSession{
  return {id,line_id:line,control_state:held?'occupied':'owned',phase:'active',direction:'incoming',
    held_by_me:held,media_available:true,local_hold:true,created_at:'2026-01-01T00:00:00Z',remote_number:''}
}
function render(source=make('first','A'),other=make('second','B',true)){
  callState.session=source
  callState.sessions=[source,other]
  return mount(PhoneControls,{props:{session:source},global:{plugins:[createI18n({legacy:false,locale:'zh-CN'})]}})
}
afterEach(()=>{vi.resetAllMocks();callState.sessions=[];callState.session=null;callState.error=''})
it('validates dialable extensions again on form submit and separates invitation codes', async()=>{
  const page=render()
  try{
    await page.get('[aria-expanded]').trigger('click')
    for(const invalid of ['20','900','0199','12345','2*3','200000']){
      await page.get('input').setValue(invalid)
      expect(page.get('[type=submit]').attributes('disabled')).toBeDefined()
      await page.get('form').trigger('submit')
    }
    expect(send).not.toHaveBeenCalled()
    for(const valid of ['201','8999']){
      await page.get('input').setValue(valid)
      await page.get('form').trigger('submit')
      await flushPromises()
      expect(send.mock.lastCall?.[2]).toEqual({action:'desk',target:valid})
    }
    await page.get('form [type=button]').trigger('click')
    await flushPromises()
    await page.get('input').setValue('043216')
    await page.get('form').trigger('submit')
    await flushPromises()
    expect(send.mock.lastCall?.[2]).toEqual({action:'invite',target:'043216'})
  }finally{page.unmount()}
})
it('continues a confirmed switch across remount without retargeting the selected phone',async()=>{
  let complete!:(reply:unknown)=>void
  send.mockImplementationOnce(()=>new Promise(resolve=>{complete=resolve}))
  const page=render()
  await page.findAll('button')[1]!.trigger('click')
  expect(send.mock.calls[0]?.slice(0,3)).toEqual(['/api/v1/calls/first/handoff','POST',{action:'hold'}])
  expect(send).toHaveBeenCalledTimes(1)
  page.unmount()
  callState.session=callState.sessions[1]!
  complete({state:'hold'})
  await flushPromises()
  expect(send.mock.calls[1]?.slice(0,3)).toEqual(['/api/v1/calls/second/handoff','POST',{action:'resume'}])
  expect(send.mock.calls.every(row=>!row[4]?.aborted)).toBe(true)
  expect(requestActiveCallRefresh).toHaveBeenCalledTimes(1)
})
it('never resumes a changed target or leaks backend errors',async()=>{
  const page=render()
  try{
    send.mockImplementationOnce(async()=>{
      callState.sessions[1]!.line_id='C'
      return {state:'hold'}
    })
    vi.mocked(requestActiveCallRefresh).mockRejectedValueOnce(Error('internal'))
    await page.findAll('button')[1]!.trigger('click')
    await flushPromises()
    expect(send).toHaveBeenCalledTimes(1)
    expect(page.text()).toContain('原通话已保持')
    expect(page.text()).not.toContain('internal')
  }finally{page.unmount()}
})
it('does not switch after a failed hold or make a request against a stale session',async()=>{
  const page=render()
  try {
    send.mockRejectedValueOnce(Error('private'))
    await page.findAll('button')[1]!.trigger('click')
    await flushPromises()
    expect(page.text()).toContain('操作未确认')
    expect(page.text()).not.toContain('private')
    callState.session=make('first','C')
    await page.findAll('button')[1]!.trigger('click')
    expect(send).toHaveBeenCalledTimes(1)
  }finally{page.unmount()}
})
it('resumes an already held call without holding it again',async()=>{
  const page=render(make('first','A',true))
  try{
    await page.get('button').trigger('click')
    await flushPromises()
    expect(send.mock.calls.map(c=>c.slice(0,3))).toEqual([['/api/v1/calls/first/handoff','POST',{action:'resume'}]])
  }finally{page.unmount()}
})
it('disables switching for unsupported local hold and same-SIM legs',async()=>{
  for(const [source,other] of [[make('first','A'),make('same','A',true)],[{...make('first','A'),local_hold:false},make('second','B',true)]] as const){
    const page=render(source,other)
    try{
      expect(page.findAll('button').find(b=>b.text().includes('切换到'))!.attributes('disabled')).toBeDefined()
      expect(send).not.toHaveBeenCalled()
    }finally{page.unmount()}
  }
})
