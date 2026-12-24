import {afterEach,expect,it,vi} from 'vitest'
import {mount,flushPromises} from '@vue/test-utils'
import {createI18n} from 'vue-i18n'
import Transport from '../src/components/RustSimHubTransport.vue'

const {send}=vi.hoisted(()=>({send:vi.fn()}))
vi.mock('../src/api/client',()=>({fixtureMode:false,writeJSON:send,submitStickPackage:vi.fn()}))
vi.mock('../src/state/confirmation',()=>({requestConfirmation:vi.fn()}))
afterEach(()=>send.mockReset())

it('supports direct pairing during discovery, clears the password and keeps node decisions independent',async()=>{
  const policy={sync_sms:true,forward_sms:false,calls:true,send_sms:true}
  const devices=Array.from({length:4},(_,i)=>({
    id:'fixture-'+i,paths:{wifi:{address:'192.168.1.'+(10+i)}},transport:'wifi',online:true,
    policy:{...policy},resources:{firmware_epoch:197,temperature_c:40,cpu_percent:12,memory_total_bytes:100,memory_available_bytes:65,uptime_seconds:100}
  }))
  send.mockImplementation(async(_path,_method,input)=>{
    if(input.action==='discover')return new Promise(()=>{})
    if(input.action==='owner_pair')return {device:devices[0]}
    if(input.action==='policy')return {device:{...devices[0],policy:input.policy}}
    return {devices:[]}
  })
  const view=mount(Transport,{global:{plugins:[createI18n({legacy:false,locale:'zh-CN'})]}})
  try{
    await flushPromises()
    const form=view.get('form')
    const fields=form.findAll('input')
    expect(fields).toHaveLength(4)
    expect(fields[3].attributes("type")).toBe("checkbox")
    await fields[0].setValue('192.168.1.10')
    await fields[1].setValue('example')
    await fields[2].setValue('example-only')
    await form.trigger('submit')
    await flushPromises()
    expect(fields[2].element.value).toBe('')
    expect(send.mock.calls.at(-1)?.[2]).toMatchObject({action:'owner_pair',policy,allow_update:true})
    expect(view.get('.stats').text()).toContain('35%')
    await view.findAll('.managed button')[2].trigger('click')
    await flushPromises()
    expect(send.mock.calls.at(-1)?.[2]).toMatchObject({action:'policy',id:'fixture-0',policy:{...policy,calls:false}})
    expect(form.findAll('[role=switch]')[2].attributes('aria-checked')).toBe('true')
    await form.findAll('[role=switch]')[0].trigger('click')
    expect(form.findAll('[role=switch]')[3].attributes('disabled')).toBeDefined()
    send.mockResolvedValue({devices})
    await view.get('.rsh-row h3').element.parentElement?.querySelector('button')?.click()
    await flushPromises()
    expect(view.findAll('.managed')).toHaveLength(4)
  }finally{view.unmount()}
})

it('filters four nodes, keeps unknown IMS distinct from LTE, and never copies credentials', async()=>{
 const policy={sync_sms:true,forward_sms:false,calls:true,send_sms:true}
 const devices=Array.from({length:4},(_,i)=>({
  id:'example-'+i,paths:{wifi:{address:'10.0.0.'+(10+i)}},transport:'wifi',online:true,registered:true,
  line_epoch:3,policy:{...policy,calls:i!==0},resources:{access_technologies:['lte'],firmware_epoch:198,app_storage_free_bytes:1048576},
  diagnostics:{signal:0,voice:'unknown',history:null,alerts:['space'],pcm:8000,pending:0,restarts:0,switches:1}
 }))
 send.mockResolvedValue({devices})
 const {requestConfirmation}=await import('../src/state/confirmation')
 vi.mocked(requestConfirmation).mockResolvedValue(true)
 const view=mount(Transport,{global:{plugins:[createI18n({legacy:false,locale:'zh-CN'})]}})
 try {
  await flushPromises()
  expect(view.findAll('.fleet-diagnostics')).toHaveLength(4)
  expect(view.get('.fleet-diagnostics').text()).toContain('LTE · IMS 未核实')
  expect(view.get('.fleet-diagnostics summary').text()).toContain('0%')
  await view.get('input[type=search]').setValue('10.0.0.11')
  expect(view.findAll('.fleet-diagnostics')).toHaveLength(1)
  await view.get('.fleet-diagnostics + details button').trigger('click')
  await flushPromises()
  expect(send.mock.calls.at(-1)?.[2]).toEqual({action:'policy',id:'example-1',policy:{...policy,calls:false}})
 } finally {view.unmount()}
})
