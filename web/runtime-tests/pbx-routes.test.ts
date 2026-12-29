import {afterEach, expect, it, vi} from 'vitest'
import {flushPromises, mount} from '@vue/test-utils'
import {createI18n} from 'vue-i18n'
import SIPPanel from '../src/components/settings/SIPPanel.vue'
import SIPRouteEditor from '../src/components/settings/SIPRouteEditor.vue'
import type {SIPLineRoute, SIPSchedule} from '../src/api/sip'
import {invalidSchedule} from '../src/utils/householdCalls'

const {read,preview}=vi.hoisted(()=>({read:vi.fn(),preview:vi.fn()}))
vi.mock('../src/api/sip',()=>({readSIPSettings:read,saveSIPSettings:vi.fn(),previewSIPRoute:preview}))
vi.mock('../src/state/workspace',()=>({
  bootstrapResource:{data:{lines:[]}},devicesResource:{data:[]},displayModuleLines:()=>[],lineKey:()=>''
}))
const globalConfig=()=>({plugins:[createI18n({legacy:false,locale:'zh-CN'})],stubs:{SelectControl:true}})
function status(activity:string,revision='a') {
  return {
    available:true,
    status:{revision,connected:true,
      configuration:{enabled:true,listen_ip:'127.0.0.1',port:5060,phone_network:'127.0.0.0/8',lines:[],
        extensions:[{number:'201',name:'Desk',allowed_lines:[],default_line:''}]},
      endpoints:[{number:'201',state:'online',activity,lines:['SIM-1']}]}
  }
}
afterEach(()=>{vi.useRealTimers();read.mockReset();preview.mockReset()})

it('refreshes exact live SIM activity and never overwrites draft fields', async()=>{
  vi.useFakeTimers({toFake:['setInterval','clearInterval']})
  read.mockResolvedValueOnce(status('ringing')).mockResolvedValueOnce(status('talking')).mockResolvedValueOnce(status('busy','b'))
  const page=mount(SIPPanel,{global:globalConfig()})
  try{
    await flushPromises()
    expect(page.get('.sip-directory').text()).toContain('响铃中')
    expect(page.get('.sip-directory').text()).toContain('SIM-1')
    const ip=page.get('input[placeholder="192.168.1.100"]')
    await ip.setValue('127.0.0.2')
    await vi.advanceTimersByTimeAsync(5000)
    expect(page.get('.sip-directory').text()).toContain('通话中')
    expect((ip.element as HTMLInputElement).value).toBe('127.0.0.2')
    await vi.advanceTimersByTimeAsync(5000)
    expect(page.text()).toContain('草稿仍然保留')
    expect(page.get('.sip-footer button').attributes('disabled')).toBeDefined()
    expect((ip.element as HTMLInputElement).value).toBe('127.0.0.2')
  }finally{page.unmount()}
  await vi.advanceTimersByTimeAsync(5000)
  expect(read).toHaveBeenCalledTimes(3)
})

const schedule:SIPSchedule={zone:'Asia/Shanghai',rules:[{day:'all',name:'Night',mode:'silent',start:'22:00',end:'07:00'}]}
const route:SIPLineRoute={line_id:'SIM-1',selector:1,ring:['201','202'],schedule}
it('prevents previewing or saving missing holiday dates and obsolete targets',()=>{
  const rule=schedule.rules[0]!
  expect(invalidSchedule(route)).toBe(false)
  expect(invalidSchedule({...route,schedule:{...schedule,rules:[{...rule,day:'holiday'}]}})).toBe(true)
  expect(invalidSchedule({...route,schedule:{...schedule,rules:[{...rule,mode:'subset',members:['203']}]}})).toBe(true)
})
const example={line_id:'SIM-1',zone:schedule.zone,local:'2026-01-02 23:00',rule:1,no_answer:'manual',seconds:0,stages:[]}
it('renders the server-selected rule for a draft time and discards a stale preview',async()=>{
  preview.mockResolvedValueOnce(example)
  const page=mount(SIPRouteEditor,{props:{route,phones:[],running:true},global:globalConfig()})
  try{
    await page.get('[type=datetime-local]').setValue('2026-01-02T23:00')
    const action=page.findAll('button').find(b=>b.text().includes('预览草稿效果'))!
    await action.trigger('click')
    await flushPromises()
    expect(preview).toHaveBeenCalledWith(route,'2026-01-02T23:00')
    expect(page.get('.plan').text()).toContain('Night')
    expect(page.get('.plan').text()).toContain('座机不响铃')
    let delayed!:(r:typeof example)=>void
    preview.mockImplementationOnce(()=>new Promise(resolve=>{delayed=resolve}))
    await action.trigger('click')
    await page.setProps({route:{...route,ring_seconds:5}})
    delayed(example)
    await flushPromises()
    expect(page.find('.plan').exists()).toBe(false)
    await page.get('article .row button:last-child').trigger('click')
    expect(page.emitted('change')).toEqual([[undefined]])
  }finally{page.unmount()}
})
