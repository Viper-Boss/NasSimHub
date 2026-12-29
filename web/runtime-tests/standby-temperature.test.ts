import { describe,expect,it } from 'vitest'
import { exportPlan,parsePlan,standbyRequest } from '../src/state/standbyPlan'
import { thermalTrend } from '../src/state/thermalTrend'
import type { Vitals } from '../src/state/moduleContacts'

const wifi={address:'192.168.16.3',certificate:'ab'.repeat(32)}
const device={id:'private',phone:'private',paths:{wifi,bluetooth:'private'},policy:{forward_sms:true,send_sms:false,sync_sms:true,calls:true},secret:'private'}
const doc=exportPlan([device])
describe('standby grant',()=>{
 it('exports only LAN pins and communication flags',()=>{
  expect(doc).not.toMatch(/private|forward_sms|secret|phone/)
  const row=parsePlan(doc)[0]!
  const proof={ticket:'once',idle:true,revoked:true,isolated:true}
  const policy={...device.policy,forward_sms:false}
  expect(standbyRequest(row,'takeover')).toEqual({action:'standby_check',paths:{wifi},policy,standby:{direction:'takeover'}})
  expect(standbyRequest(row,'failback',{code:'001234',proof})).toEqual({action:'standby_claim',code:'001234',paths:{wifi},policy,standby:{direction:'failback',...proof}})
  expect(()=>standbyRequest(row,'takeover',{code:'',proof})).toThrow()
  expect(()=>standbyRequest(row,'takeover',{code:'001234',proof:{...proof,revoked:false}})).toThrow()
 })
 it('rejects repeated identities, public addresses, extra fields and malformed plans',()=>{
  expect(()=>exportPlan([device,device])).toThrow()
  for(const item of [doc.replace(wifi.address,'192.0.2.20'),doc.replace('true','1'),doc.replace('true','true,"extra":42'),doc.replace('v1','v2'),doc.replace(wifi.certificate,'bad'),' ',doc.padEnd(16385)]) expect(()=>parsePlan(item)).toThrow()
 })
})
function node(): Vitals {
 const history=Array.from({length:17},(_,i)=>({at:new Date(1e12+i*15000).toISOString(),cpu:82,temperature:76+i/4,uptime:1000+i*15,signal:null,free:null,memory:null}))
 return {active:true,registered:true,temperature:78,signal:null,ims:'unknown',online:250,seen:history[16]!.at,history,alerts:[]}
}
describe('temperature and sustained load',()=>{
 it('distinguishes critical heat from correlated usage',()=>{
  const n=node()
  expect(thermalTrend(n)).toMatchObject({sustained:true,change:2,level:'hot',minutes:4})
  n.temperature=74
  expect(thermalTrend(n)?.sustained).toBe(false)
  n.temperature=90
  n.history[11]!.cpu=10
  expect(thermalTrend(n)).toMatchObject({sustained:false,level:'critical'})
  n.active=false
  expect(thermalTrend(n)).toBeNull()
 })
 it('breaks on gap, missing sample, reboot or reconnection',()=>{
  for (const change of [(n:Vitals)=>{n.history.splice(3,4)},(n:Vitals)=>{n.history[4]!.temperature=null},(n:Vitals)=>{n.history[8]!.uptime=1},(n:Vitals)=>{n.online=0},(n:Vitals)=>{n.seen=undefined}]) {
   const n=node()
   change(n)
   expect(thermalTrend(n)?.sustained).toBe(false)
  }
 })
})
