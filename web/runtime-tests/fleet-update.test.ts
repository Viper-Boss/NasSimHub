import {afterEach,expect,it,vi} from 'vitest'
import {mount,flushPromises} from '@vue/test-utils'
import {createI18n} from 'vue-i18n'
import Transport from '../src/components/RustSimHubTransport.vue'

const {upload,send,approve}=vi.hoisted(()=>({upload:vi.fn(),send:vi.fn(),approve:vi.fn()}))
vi.mock('../src/api/client',()=>({fixtureMode:false,writeJSON:send,submitStickPackage:upload}))
vi.mock('../src/state/confirmation',()=>({requestConfirmation:approve}))
afterEach(()=>{vi.resetAllMocks();vi.useRealTimers()})

it.each(['delegated','installed only','restored','invalid signature','cancel','lost response','rollback','hot','address change','success'])('signed fleet update stops safely on %s',async mode=>{
  vi.useFakeTimers({toFake:['setInterval','clearInterval','setTimeout','clearTimeout']})
  const devices=Array.from({length:2},(_,i)=>({
    update_authorized:mode==='delegated'||mode==='restored'||mode==='installed only',id:'example-'+i,paths:{wifi:{address:'10.0.0.'+(10+i),certificate:'ab'.repeat(32)}},transport:'wifi',
    last_seen:'2026-01-01T01:00:00Z',line_epoch:2,online:true,registered:true,
    in_call:false,diagnostics:{alerts:[] as string[],history:[],voice:'unknown',signal:null},
    resources:{firmware_epoch:198,temperature_c:40,cpu_percent:12,memory_total_bytes:100,memory_available_bytes:65,uptime_seconds:100}
  }))
  send.mockImplementation(async(_url,_method,input)=>input.action==='update_receipt'?mode==='installed only'?{state:'installed',epoch:199,manifest_sha256:'ac'.repeat(32)}:{state:'received',epoch:199,request_id:'test-receipt',manifest_sha256:'ac'.repeat(32),phase:mode==='restored'?'restored':'confirmed'}:{devices:structuredClone(devices)})
  const preview={state:'preview',verified:mode!=='invalid signature',manifest_sha256:'ac'.repeat(32),epoch:199}
  upload.mockResolvedValueOnce(preview).mockResolvedValueOnce({...preview,state:'received',request_id:'test-receipt'})
  if(mode==='lost response')upload.mockReset().mockResolvedValueOnce(preview).mockRejectedValueOnce(new Error('unconfirmed'))
  approve.mockResolvedValue(mode!=='cancel')
  const view=mount(Transport,{global:{plugins:[createI18n({legacy:false,locale:'en-US'})]}})
  try{
    await flushPromises()
    const file=view.get('input[type=file]')
    Object.defineProperty(file.element,'files',{value:[new File(['RSHAPP01'+'0'.repeat(100)],'demo.rshapp')]})
    await file.trigger('change')
    const form=view.findAll('form').at(-1)!
    for(const box of form.findAll('input[type=checkbox]'))await box.setValue(true)
    await form.trigger('submit')
    await flushPromises()
    expect(upload).toHaveBeenCalledTimes(mode==='invalid signature'||mode==='cancel'?1:2)
    const metadata=JSON.parse(upload.mock.calls[0][0].get('metadata'))
    expect(metadata.target).toMatchObject({address:'10.0.0.10',line_epoch:2,installed:198})
    if(mode==='delegated'||mode==='restored'){
      expect(metadata).not.toHaveProperty('password')
      expect(metadata).not.toHaveProperty('username')
      expect(form.find('input[type=password]').exists()).toBe(false)
    }
    if(mode==='invalid signature')expect(approve).not.toHaveBeenCalled()
    if(['delegated','installed only','restored','rollback','hot','address change','success'].includes(mode)){
      for(let tick=1;tick<=4;tick++){
        devices[0]!.last_seen='2026-01-01T01:00:0'+tick+'Z'
        devices[0]!.resources.firmware_epoch=mode==='rollback'&&tick>1?198:199
        if(mode==='hot'&&tick>1)devices[0]!.diagnostics.alerts=['hot']
        if(mode==='address change'&&tick>1)devices[0]!.paths.wifi.address='10.0.0.20'
        await vi.advanceTimersByTimeAsync(5000)
        await flushPromises()
      }
      expect(upload).toHaveBeenCalledTimes(mode==='success'||mode==='delegated'?3:2)
      if(mode==='installed only'){
        await vi.advanceTimersByTimeAsync(480000)
        await flushPromises()
        expect(view.text()).toContain('Receipt unavailable')
        expect(upload).toHaveBeenCalledTimes(2)
      }
      if(mode==='rollback'||mode==='restored')expect(view.text()).toContain('rollback')
      if(mode==='hot')expect(view.text()).toContain('temperature and storage')
      if(mode==='address change')expect(view.text()).toContain('Device identity')
    }
    if(mode==='lost response')expect(view.text()).toContain('Submission unconfirmed')
  }finally{view.unmount()}
})

it('checks the current installation without exposing a private receipt or submitting an upgrade',async()=>{
  const target={address:'10.0.0.10',certificate:'ab'.repeat(32)}
  const device={id:'demo',paths:{wifi:target},update_authorized:true,online:true,
    line_epoch:3,registered:true,in_call:false,transport:'wifi',resources:{firmware_epoch:219},diagnostics:{alerts:[]}}
  const response={state:'installed',epoch:219,manifest_sha256:'ac'.repeat(32)}
  send.mockImplementation(async(_url,_method,input)=>input.action==='update_receipt'?response:{devices:[device]})
  const view=mount(Transport,{global:{plugins:[createI18n({legacy:false,locale:'en-US'})]}})
  try{
    await flushPromises()
    const check=view.get('.verify-installed')
    await check.trigger('click')
    await flushPromises()
    expect(send.mock.calls.find(c=>c[2].action==='update_receipt')?.[2]).toEqual({
      action:'update_receipt',id:'demo',target:{...target,line_epoch:3,installed:219},
    })
    expect(view.text()).toContain('1.219 · Installation confirmed by device')
    expect(view.text()).toContain('No matching request receipt')
    expect(view.text()).not.toContain('Update receipt confirmed')
    response.epoch=218
    await check.trigger('click')
    await flushPromises()
    expect(view.text()).toContain('Receipt unavailable')
    expect(view.text()).not.toContain('Installation confirmed by device')
    expect(upload).not.toHaveBeenCalled()
    expect(approve).not.toHaveBeenCalled()
  }finally{view.unmount()}
})
