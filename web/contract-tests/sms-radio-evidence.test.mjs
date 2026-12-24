import assert from 'node:assert/strict'
import test from 'node:test'
import { radioEvidence } from '../src/utils/radioEvidence.ts'
import { smsEvidenceRows } from '../src/views/messages/smsEvidence.ts'
import { parseMessage } from '../src/api/normalize.ts'

const now = Date.parse('2026-01-03T09:00:00Z')
const iso = age => new Date(now - age).toISOString()
const device = { imei:'one', present:true, current_iccid:'test', last_seen:iso(10), signal_quality:87 }
const line = { id:'line', iccid:'test', device_imei:'one', signal_quality:0, state:'registered' }
const hw = { capabilities:{radio:{backend:'nassimhub-node'}}, line_id:'line', radio:{},
  node_voice:{result:'volte', checked_at:iso(20)} }
test('zero signal, missing data, no service and errors are distinct', () => {
  assert.equal(radioEvidence(line,device,hw,now,false).signal,0)
  assert.equal(radioEvidence({...line,signal_quality:undefined},device,hw,now,false).signal,87)
  assert.equal(radioEvidence({...line,signal_quality:101},{...device,signal_quality:null},hw,now,false).state,'missing')
  assert.equal(radioEvidence({...line,state:'idle'},device,hw,now,false).state,'noService')
  assert.equal(radioEvidence({...line,registration_state_known:true,registration_state:'denied'},device,hw,now,false).state,'denied')
  assert.equal(radioEvidence(line,device,hw,now,true).state,'interrupted')
  assert.equal(radioEvidence(line,device,hw,now,true).signal,undefined)
})
test('device age and IMS are independent and bounded', () => {
  const stale = radioEvidence(line,device,hw,now + 120_000,false)
  assert.equal(stale.state,'stale')
  assert.equal(stale.signal,undefined)
  assert.equal(stale.previous,87)
  assert.equal(stale.ims.result,'volte')
  assert.equal(radioEvidence(line,device,hw,now+86400000,false).imsState,'imsStale')
  assert.equal(radioEvidence(line,device,hw,now+86400000,false).ims,undefined)
  assert.equal(radioEvidence(line,device,hw,now-50,false).imsState,'clock')
  assert.equal(radioEvidence(line,device,{...hw,node_voice:undefined},now,false).imsState,'unknown')
})
test('hardware mismatch and SIM changes cannot supply current signal or IMS', () => {
  for (const result of [
    radioEvidence(line,device,{...hw,line_id:'other'},now,false),
    radioEvidence(line,{...device,current_iccid:'other'},hw,now,false)
  ]) {
    assert.equal(result.state,'mismatch')
    assert.equal(result.signal,undefined)
    assert.equal(result.ims,undefined)
    assert.equal(result.snapshotAt,null)
  }
})
const sms = {id:'13',direction:'incoming'}
const row = {state:'sent',attempts:2,backup:false}
const info = {...sms,read:false,dispatches:[row,{...row,state:'failed',backup:true}]}
test('forwarding results are not a read receipt and are admin only', () => {
  assert.deepEqual(smsEvidenceRows(info,sms,false,false),['Your account · Unread'])
  const admin = smsEvidenceRows(info,sms,true,false)
  assert.equal(admin.length,3)
  assert.match(admin[1],/Sent/)
  assert.match(admin[2],/Failed.*Backup/)
  assert.match(admin[0],/Unread/)
  assert.throws(()=>smsEvidenceRows({...info,id:'14'},sms,true,false))
  assert.throws(()=>smsEvidenceRows({...info,dispatches:[{...row,state:'raw backend value'}]},sms,true,false))
  assert.match(smsEvidenceRows({...info,dispatches:[]},sms,true,true)[1],/无匹配/)
})
test('an explicitly empty delivery field never defaults to submitted', () => {
  const message = parseMessage({id:14,line_id:'test',peer:'test',type:2,delivery_status:''})
  assert.equal(message.delivery_status,'')
  assert.deepEqual(smsEvidenceRows(message,message,true,false),['No delivery report'])
  assert.deepEqual(smsEvidenceRows({...message,receipt:'delivered'},message,true,false),['Carrier report · Delivered'])
})
