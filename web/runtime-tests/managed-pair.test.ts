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
    expect(fields).toHaveLength(3)
    await fields[0].setValue('192.168.1.10')
    await fields[1].setValue('example')
    await fields[2].setValue('example-only')
    await form.trigger('submit')
    await flushPromises()
    expect(fields[2].element.value).toBe('')
    expect(send.mock.calls.at(-1)?.[2]).toMatchObject({action:'owner_pair',policy})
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
