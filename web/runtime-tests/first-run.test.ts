import { mount, flushPromises } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import Guide from '../src/views/FirstRunGuide.vue'
import { sessionState } from '../src/state/session'
import { bootstrapResource } from '../src/state/workspace'

const api=vi.hoisted(()=>({step:'1',replace:vi.fn(),push:vi.fn(),confirm:vi.fn(),dial:vi.fn(),compose:vi.fn(),record:vi.fn(),forwarders:vi.fn()}))
vi.mock('vue-router',()=>({useRouter:()=>api,useRoute:()=>({query:{step:api.step}})}))
vi.mock('../src/router/messageRoute',()=>({messageComposeRoute:api.compose}))
vi.mock('../src/state/session',async()=>({sessionState:(await import('vue')).reactive({status:'authenticated',userID:'u1',username:'admin',role:'admin'})}))
vi.mock('../src/state/workspace',async()=>{
  const bootstrapResource=(await import('vue')).reactive({status:'ready',data:{
    line_settings:{default_line_id:'line1'},
    lines:[{id:'line1',iccid:'card',device_imei:'device',state:'registered',capabilities:{message:true,dial:true,media:true}}]
  }})
  return {bootstrapResource,loadBootstrap:async()=>bootstrapResource.data,lineLabel:()=> 'Line A',lineCanPlaceVoiceCall:()=>true}
})
vi.mock('../src/state/ui',()=>({openDialer:api.dial}))
vi.mock('../src/state/confirmation',()=>({requestConfirmation:api.confirm}))
vi.mock('../src/state/recording',()=>({recordingSettingsState:{status:'ready',data:{default_enabled:false,revision:9}},
  loadRecordingSettings:async()=>true,updateDefaultRecording:api.record}))
vi.mock('../src/api/client',()=>({getForwarderSettings:api.forwarders}))

const line=bootstrapResource.data!.lines[0]!
async function page(step:number){
  api.step=String(step)
  const view=mount(Guide,{global:{plugins:[createI18n({legacy:false,locale:'en'})],stubs:{SelectControl:true}}})
  await flushPromises()
  return view
}
beforeEach(()=>{
  Object.assign(sessionState,{role:'admin',userID:'u1'})
  Object.assign(line,{state:'registered',iccid:'card'})
  api.confirm.mockResolvedValue(false)
})
afterEach(()=>{vi.resetAllMocks();vi.unstubAllGlobals()})

it('requires the active admin session even for direct links',async()=>{
  Object.assign(sessionState,{role:'member'})
  const view=await page(5)
  expect(view.find('.guide').exists()).toBe(false)
  expect(api.forwarders).not.toHaveBeenCalled()
  view.unmount()
})

it.each([[1,'security'],[2,'node-pairing'],[5,'forwarding']] as const)('opens the trusted panel for step %d after confirmation',async(step,section)=>{
  api.forwarders.mockResolvedValue({settings:{forwarders:[{enabled:true}]}})
  const view=await page(step)
  try{
    if(step===5)expect(view.text()).toContain('Enabled channels · 1')
    await view.get('article button').trigger('click')
    await flushPromises()
    expect(api.push).not.toHaveBeenCalled()
    api.confirm.mockResolvedValue(true)
    await view.get('article button').trigger('click')
    await flushPromises()
    expect(api.push).toHaveBeenCalledWith({name:'settings',params:{section}})
  }finally{view.unmount()}
})

it.each([3,4])('opens only the selected editor after a valid line check for step %d',async step=>{
  const view=await page(step)
  try{
    const button=view.get('[data-action=test]')
    expect(button.attributes('disabled')).toBeDefined()
    await view.get('input').setValue('+15550102345')
    await button.trigger('click')
    await flushPromises()
    expect(api.compose).not.toHaveBeenCalled()
    expect(api.dial).not.toHaveBeenCalled()
    api.confirm.mockResolvedValue(true)
    api.compose.mockReturnValue({query:{compose:'opaque'}})
    await button.trigger('click')
    await flushPromises()
    if(step===3){
      expect(api.compose).toHaveBeenCalledWith({recipient:'+15550102345',name:'',lineKey:'line1'})
      expect(api.push).toHaveBeenCalledWith({query:{compose:'opaque'}})
      expect(api.dial).not.toHaveBeenCalled()
    }else{
      expect(api.dial).toHaveBeenCalledWith('+15550102345','','line1')
      expect(api.compose).not.toHaveBeenCalled()
    }
  }finally{view.unmount()}
})

it('blocks a changed SIM and an offline line',async()=>{
  const view=await page(3)
  try{
    await view.get('input').setValue('15550102345')
    api.confirm.mockImplementation(async()=>{line.iccid='changed';return true})
    await view.get('[data-action=test]').trigger('click')
    await flushPromises()
    expect(api.compose).not.toHaveBeenCalled()
    expect(view.get('input').element.value).toBe('')
    line.state='offline'
    await flushPromises()
    expect(view.get('input').attributes('disabled')).toBeDefined()
  }finally{view.unmount()}
})

it('stops the microphone even if permission is granted after leaving',async()=>{
  const track={readyState:'live',stop:vi.fn()}
  let release!:()=>void
  const getUserMedia=vi.fn(()=>new Promise(resolve=>{release=()=>resolve({getTracks:()=>[track],getAudioTracks:()=>[track]})}))
  vi.stubGlobal('navigator',{mediaDevices:{getUserMedia}})
  const view=await page(4)
  expect(getUserMedia).not.toHaveBeenCalled()
  await view.get('[data-action=microphone]').trigger('click')
  view.unmount()
  release()
  await flushPromises()
  expect(track.stop).toHaveBeenCalledTimes(1)
  expect(api.dial).not.toHaveBeenCalled()
})

it('writes the revision-controlled recording default only on consent and invalidates pending requests on logout',async()=>{
  const view=await page(6)
  try{
    const button=view.get('[data-action=recording]')
    await button.trigger('click')
    await flushPromises()
    expect(api.record).not.toHaveBeenCalled()
    api.confirm.mockResolvedValueOnce(true)
    api.record.mockResolvedValue(true)
    await button.trigger('click')
    await flushPromises()
    expect(api.record).toHaveBeenCalledWith(true)
    api.confirm.mockImplementation(async()=>{Object.assign(sessionState,{userID:'u2'});return true})
    await button.trigger('click')
    await flushPromises()
    expect(api.record).toHaveBeenCalledTimes(1)
  }finally{view.unmount()}
})
