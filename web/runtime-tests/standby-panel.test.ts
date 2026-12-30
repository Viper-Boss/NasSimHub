import {afterEach,expect,it,vi} from 'vitest'
import {mount,flushPromises} from '@vue/test-utils'
import {createI18n} from 'vue-i18n'
import Standby from '../src/components/StandbyPlan.vue'
import {exportPlan} from '../src/state/standbyPlan'

const {send,approve}=vi.hoisted(()=>({send:vi.fn(),approve:vi.fn()}))
vi.mock('../src/api/client',()=>({fixtureMode:false,writeJSON:send}))
vi.mock('../src/state/confirmation',()=>({requestConfirmation:approve}))
afterEach(()=>vi.resetAllMocks())

it.each(['wrong pin','partition','incomplete','cancel','unknown','success','failback','expired'])('operator-approved takeover: %s',async mode=>{
 const wifi={address:'10.0.0.8',certificate:'ab'.repeat(32)}
 const policy={sync_sms:true,calls:true,send_sms:false}
 const file=exportPlan([{paths:{wifi},policy}])
 const panel=mount(Standby,{props:{devices:[],disabled:false},global:{plugins:[createI18n({legacy:false,locale:'en-US'})]}})
 try {
  const details=panel.get('details')
  details.element.setAttribute('open','')
  await details.trigger('toggle')
  const upload=panel.get('input[type=file]')
  Object.defineProperty(upload.element,'files',{value:[{size:file.length,text:async()=>file}]})
  await upload.trigger('change')
  await flushPromises()
  expect(send).not.toHaveBeenCalled()
  const direction=mode==='failback'?'failback':'takeover'
  if(mode==='failback') await panel.findAll('button').find(b=>b.text().includes('Return to primary'))!.trigger('click')
  if(mode==='partition') send.mockRejectedValueOnce(Error())
  else send.mockResolvedValueOnce({verified:mode!=='wrong pin',ticket:'once'})
  if(mode==='expired') vi.useFakeTimers({toFake:['setTimeout','clearTimeout']})
  await panel.findAll('button').find(b=>b.text().includes('Verify identity'))!.trigger('click')
  await flushPromises()
  expect(send.mock.calls[0][2]).toEqual({action:'standby_check',paths:{wifi},policy:{...policy,forward_sms:false}, standby:{direction}})
  if (mode==='wrong pin'||mode==='partition') {
    expect(panel.find('form').exists()).toBe(false)
    return
  }
  approve.mockResolvedValueOnce(mode!=='cancel')
  if (mode==='unknown') send.mockRejectedValueOnce(Error())
  else send.mockResolvedValueOnce({device:{paths:{wifi}}})
  if(mode==='expired') {
   await vi.advanceTimersByTimeAsync(300000)
   expect(panel.find('form').exists()).toBe(false)
   return
  }
  for(const checkbox of panel.findAll('input[type=checkbox]').slice(0,mode==='incomplete'?2:3))await checkbox.setValue(true)
  await panel.get('input[type=password]').setValue('001234')
  await panel.get('form').trigger('submit')
  await flushPromises()
  if(mode==='incomplete') {
   expect(send).toHaveBeenCalledTimes(1)
   expect(approve).not.toHaveBeenCalled()
   return
  }
  expect(send).toHaveBeenCalledTimes(mode==='cancel'?1:2)
  if(mode!=='cancel') expect(send.mock.calls[1][2]).toEqual({action:'standby_claim',paths:{wifi},code:'001234',policy:{...policy,forward_sms:false},standby:{direction,ticket:'once',isolated:true,idle:true,revoked:true}})
  expect(Boolean(panel.emitted('refresh'))).toBe(mode!=='cancel')
  expect(panel.html()).not.toContain('001234')
 } finally {panel.unmount();vi.useRealTimers()}
})
