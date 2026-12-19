import test from 'node:test'
import assert from 'node:assert/strict'
import { adaptiveAudio, rating, safeQuality, levelHistory, readHistory } from '../src/state/linkQuality.ts'

test('No identifiers, timestamp, imported strings or missing metrics in scores',()=>{
 const row={phone:'fixture-private',at:123456789,codec:'fixture-private',delay:50,loss:0,jitter:10}
 assert.deepEqual(safeQuality([row]),[{delay:50,loss:0,jitter:10,score:95}])
 assert.equal(rating({...row,loss:null}),null)
 assert.equal(safeQuality([{...row,delay:'fixture-private'}])[0].score,null)
 assert.equal(safeQuality(Array(30).fill(row)).length,20)
})
test('Audio adaptation waits for sustained deterioration and recovery',async()=>{
 const adapt=adaptiveAudio(), caps=[]
 let maxBitrate=42000
 const sender={track:{kind:'audio'},getParameters:()=>({encodings:[{maxBitrate}]}),setParameters:async p=>{
   maxBitrate=p.encodings[0].maxBitrate
   caps.push(maxBitrate)
 }}
 const rx={track:{kind:'audio'},jitterBufferTarget:null}
 const pc={getSenders:()=>[sender],getReceivers:()=>[rx]}
 const bad={jitter:50,delay:100,loss:2},good={jitter:4,delay:110,loss:0}
 for(let i=0;i<2;i++)await adapt(pc,bad,bad)
 assert.equal(caps.length,0)
 await adapt(pc,bad,bad)
 assert.deepEqual(caps,[24000])
 assert.equal(rx.jitterBufferTarget,80)
 for(let i=0;i<9;i++)await adapt(pc,good,good)
 assert.equal(caps.length,1)
 await adapt(pc,good,good)
 assert.deepEqual(caps,[24000,42000])
 assert.equal(rx.jitterBufferTarget,null)
})

test('One-way impairment changes only the affected direction',async()=>{
 const adapt=adaptiveAudio(),caps=[]
 const sender={track:{kind:'audio'},getParameters:()=>({encodings:[{}]}),setParameters:async p=>caps.push(p.encodings[0].maxBitrate)}
 const rx={track:{kind:'audio'},jitterBufferTarget:30}
 const pc={getSenders:()=>[sender],getReceivers:()=>[rx]}
 const poor={jitter:80,delay:80,loss:4},clear={jitter:10,delay:90,loss:0}
 for(let i=0;i<4;i++)await adapt(pc,poor)
 assert.equal(caps.length,0)
 assert.equal(rx.jitterBufferTarget,80)
 for(let i=0;i<10;i++)await adapt(pc,clear,poor)
 assert.deepEqual(caps,[24000])
 assert.equal(rx.jitterBufferTarget,30)
})

test('peak history separates measured silence, missing samples, and long-call gaps',()=>{
  const h=levelHistory()
  h.add(0,0,null)
  h.add(3,12,9)
  h.add(3.5,8,100)
  h.add(7,null,0)
  assert.deepEqual(h.data.up,[0,12,null,null])
  assert.deepEqual(h.data.down,[null,100,null,0])
  h.add(120,25,19)
  assert.equal(h.data.span,4)
  assert.equal(h.data.up[0],12)
  assert.equal(h.data.down[0],100)
  h.add(7200,90,5)
  assert.ok(h.data.up.length<=60)
  assert.equal(h.data.up.at(-1),90)
  assert.equal(h.data.down.at(-1),5)
})

test('timeline marks only sustained events and sanitizes restored records',()=>{
  const h=levelHistory()
  h.check('receiveLoss',1,true)
  h.check('receiveLoss',2,true)
  h.reset()
  h.check('receiveLoss',3,true)
  assert.deepEqual(h.data.faults,{})
  h.check('receiveLoss',4,true)
  h.check('receiveLoss',5,true)
  h.check('receiveLoss',6,true)
  assert.deepEqual(h.data.faults,{receiveLoss:5})
  const raw={span:2,up:[0,101,'private'],down:[-1,null,15],faults:{...h.data.faults,extra:'private',sendLoss:-30}}
  assert.deepEqual(readHistory(raw),{span:2,up:[0,null,null],down:[null,null,15],faults:{receiveLoss:5}})
  assert.equal(readHistory(undefined),undefined)
  assert.equal(readHistory({...raw,down:[]}),undefined)
  assert.equal(readHistory({...raw,up:Array(61),down:Array(61)}),undefined)
  assert.equal(JSON.stringify(safeQuality([{history:raw}])).includes('history'),false)
})
