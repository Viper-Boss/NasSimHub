import { it, expect } from 'vitest'
import { suggestLine } from '../src/utils/lineSuggestion'
import type { LineSummary } from '../src/api/types'

function line(id:string,signal:number,iso='CN'):LineSummary{
  return {id,home_country_iso:iso,signal_quality:signal,registration_state_known:true,
    registration_state:'home',capabilities:{dial:true,media:true}} as LineSummary
}
const target='+12025550123'
const free=new Set<string>()
it('uses the international SIM numbers and modem state reported by paired sticks',()=>{
  const lines=[line('first',72),line('second',55)].map(row=>({...row,registration_state_known:false,
    state:'registered',home_country_iso:'',phone_number:'+8613800138000'}))
  expect(suggestLine(lines,free,'13800138001')?.line.id).toBe('first')
})
it('uses measured signal, remaining voice minutes, and an unambiguous country without changing input order',()=>{
  const a=line('a',80),b=line('b',70,'US')
  const lines=[a,b]
  expect(suggestLine(lines,free,target)?.line).toBe(b)
  expect(suggestLine(lines,free,'2025550123')).toBeUndefined()
  b.quota={voice_total:100,voice_used:100} as LineSummary['quota']
  expect(suggestLine(lines,free,target)?.line).toBe(a)
  b.quota!.voice_used=80
  expect(suggestLine(lines,free,target)).toMatchObject({line:b,minutes:20,country:'US',same:true})
  b.roaming=true
  expect(suggestLine(lines,free,target)?.line).toBe(a)
  expect(lines.map(row=>row.id)).toEqual(['a','b'])
})
it('skips service numbers, ambiguous ties, busy, restricted, offline and incapable lines',()=>{
  const a=line('a',80),b=line('b',80)
  expect(suggestLine([a,b],free,target)).toBeUndefined()
  b.signal_quality=45
  expect(suggestLine([a,b],free,'13800138000')?.line).toBe(a)
  for(const number of ['','112','10086','*123#','+1'])expect(suggestLine([a,b],free,number)).toBeUndefined()
  expect(suggestLine([a,b],new Set(['a']),target)).toBeUndefined()
  for(const change of [{emergency_only:true},{registration_state:'denied'},{module_only:true},
    {capabilities:{dial:false,media:true}},{trust_notice:{enforced:true,outgoing_allowed:false}}]){
    expect(suggestLine([{...a,...change} as LineSummary,b],free,target)).toBeUndefined()
  }
})

it('uses voice-ready registrations but rejects stale or messaging-only lines',()=>{
  const a=line('a',95), b=line('b',60)
  a.registration_state='home-csfb-not-preferred'
  expect(suggestLine([a,b],free,target)?.line).toBe(a)
  a.registration_state='roaming-csfb-not-preferred'
  expect(suggestLine([a,b],free,target)?.line).toBe(b)
  a.registration_state='home-sms-only'
  expect(suggestLine([a,b],free,target)).toBeUndefined()
  a.registration_state='home'
  for(const state of ['failed','locked','disabled','offline','searching']){
    expect(suggestLine([{...a,state},b],free,target)).toBeUndefined()
  }
})
