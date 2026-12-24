import { expect, it } from 'vitest'
import { voiceEvidence } from '../src/state/voiceEvidence'
import type { CallSession, DeviceHardwareConfiguration, LineSummary } from '../src/api/types'

const line={id:'first',registration_state:'home',registration_state_known:true,serving_radio:{access_technology:'lte'}} as LineSummary
const hardware={line_id:'first',details:{},volte:{policy:'enabled'}} as DeviceHardwareConfiguration
const playback={active:true,callID:'other-call',codec:'OPUS'}
const session={id:'call',line_id:'first',phase:'active'} as CallSession

it('accepts a registered modem with LTE bitmask but no separate registration code',()=>{
  const modem={...line,registration_state_known:false,state:'registered',serving_radio:undefined,access_technologies:1<<14}
  expect(voiceEvidence({line:modem,hardware,session:null,bearer:''},playback,true)[0][1]).toBe('LTE · 已驻网')
})

it('never treats LTE, enabled policy, or an unrelated browser codec as IMS or a live bearer',()=>{
  const rows=voiceEvidence({line,hardware,session,bearer:''},playback,true)
  expect(rows.map(row=>row[1])).toEqual(['LTE · 已驻网','未上报','未上报','未上报','未上报'])
})

it('keeps the actual bearer separate from a bounded historical sample and WebRTC codec',()=>{
  const now=Date.now()
  const input={line,hardware,session,bearer:'GSM / CS',ims:{checked_at:new Date(now).toISOString(),result:'volte' as const}}
  const local={...playback,callID:'call',lineID:'first'}
  expect(voiceEvidence(input,{...local,lineID:'other'},false,now)[4][1]).toBe('Not reported')
  expect(voiceEvidence(input,local,false,now).map(row=>row[1])).toEqual(['LTE · Registered','VoLTE','GSM / CS','Not reported','OPUS'])
  expect(voiceEvidence(input,local,false,now+86400001)[1][1]).toBe('Not reported')
  expect(voiceEvidence({...input,session:{...session,line_id:'other'}},local,false,now)[2][1]).toBe('No active call')
})
