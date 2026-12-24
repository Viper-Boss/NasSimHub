import {afterEach,expect,it,vi} from 'vitest'
import {mount,flushPromises} from '@vue/test-utils'
import {createI18n} from 'vue-i18n'
import Transport from '../src/components/RustSimHubTransport.vue'
import {automaticCatalogEnabled,probeMicrophone,reserveCatalogCheck,setAutomaticCatalog} from '../src/state/fleetCheck'

const {send,download,submit}=vi.hoisted(()=>({send:vi.fn(),download:vi.fn(),submit:vi.fn()}))
vi.mock('../src/api/client',()=>({fixtureMode:false,writeJSON:send,submitStickPackage:submit,fetchStickRelease:download}))
vi.mock('../src/state/confirmation',()=>({requestConfirmation:vi.fn()}))
afterEach(()=>{
  vi.resetAllMocks()
  vi.unstubAllGlobals()
  localStorage.clear()
})

// The page also reads the local update status of its own gateway. That request
// carries nothing but its action and never starts a check.
function requests(){
  const local=send.mock.calls.filter(call=>String(call[0]).endsWith('/auto-update'))
  expect(local.every(call=>JSON.stringify(call[2])==='{"action":"status"}')).toBe(true)
  return send.mock.calls.filter(call=>!local.includes(call))
}

async function openPage(inCall=false) {
  const diagnostics={signal:90,alerts:[],voice:'unknown',restarts:1,history:[
    {at:'2026-12-20T12:00:00Z',signal:90,uptime:1234},
    {at:'2026-12-20T12:00:20Z',signal:60,uptime:4}
  ]}
  const devices=[{id:'example-test',in_call:inCall,paths:{},online:true,resources:{},diagnostics}]
  send.mockImplementation(async(_path,_method,input)=>input.action==='list'?{devices}:{packages:[]})
  const page=mount(Transport,{global:{plugins:[createI18n({legacy:false,locale:'en-US'})]}})
  await flushPromises()
  return page
}

it('only checks after opt-in, with no downloads or device identifiers, and throttles revisits',async()=>{
  const page=await openPage()
  try{
    expect(requests()).toHaveLength(1)
    expect(automaticCatalogEnabled()).toBe(false)
    await page.get('.auto-catalog').setValue(true)
    await flushPromises()
    expect(requests().at(-1)?.[2]).toEqual({action:'release_list'})
    expect(page.text()).toContain('No eligible stable packages')
  }finally{page.unmount()}
  const returnVisit=await openPage()
  try{
    expect(send.mock.calls.filter(c=>c[2].action==='release_list')).toHaveLength(1)
    expect(returnVisit.text()).toContain('last 24 hours')
    await returnVisit.get('.auto-catalog').setValue(false)
    expect(automaticCatalogEnabled()).toBe(false)
    expect(download).not.toHaveBeenCalled()
    expect(submit).not.toHaveBeenCalled()
  }finally{returnVisit.unmount()}
})

it('reserves a daily attempt before accessing any remote service',()=>{
  const now=Date.now()
  expect(reserveCatalogCheck(now)).toBe('off')
  expect(setAutomaticCatalog(true)).toBe(true)
  expect(reserveCatalogCheck(now)).toBe('ready')
  expect(reserveCatalogCheck(now+86399999)).toBe('recent')
  expect(reserveCatalogCheck(now+86400000)).toBe('ready')
  expect(setAutomaticCatalog(false)).toBe(true)
  expect(reserveCatalogCheck(now+172800000)).toBe('off')
})

it('requests audio only after a click, releases late streams after unmount and marks uptime drops',async()=>{
  vi.stubGlobal('isSecureContext',true)
  let finish!: (value:unknown)=>void
  const capture=vi.fn(()=>new Promise(resolve=>{finish=resolve}))
  vi.stubGlobal('navigator',{mediaDevices:{getUserMedia:capture}})
  const page=await openPage()
  try{
    expect(capture).not.toHaveBeenCalled()
    expect(page.findAll('.reboot-point')).toHaveLength(1)
    await page.get('.fleet-inspect').trigger('click')
    await flushPromises()
    expect(capture).toHaveBeenCalledWith({audio:true,video:false})
    expect(page.get('.fleet-inspect').attributes('disabled')).toBeDefined()
    expect(requests().every(call=>call[2].action==='list')).toBe(true)
  }finally{page.unmount()}
  const track={readyState:'live',enabled:true,muted:false,stop:vi.fn()}
  finish({getAudioTracks:()=>[track],getTracks:()=>[track]})
  await flushPromises()
  expect(track.stop).toHaveBeenCalledOnce()
})

it('does not open a microphone while a device has an active call',async()=>{
  const capture=vi.fn()
  vi.stubGlobal('navigator',{mediaDevices:{getUserMedia:capture}})
  const page=await openPage(true)
  try {
    await page.get('.fleet-inspect').trigger('click')
    await flushPromises()
    expect(capture).not.toHaveBeenCalled()
    expect(page.text()).toContain('Microphone check skipped')
  }finally{page.unmount()}
})

it.each([
  ['NotAllowedError','micDenied'],
  ['NotFoundError','micMissing'],
  ['NotReadableError','micBusy']
])('distinguishes microphone failure %s',async(name,expected)=>{
  vi.stubGlobal('isSecureContext',true)
  vi.stubGlobal('navigator',{mediaDevices:{getUserMedia:vi.fn().mockRejectedValue({name})}})
  expect(await probeMicrophone()).toBe(expected)
})
