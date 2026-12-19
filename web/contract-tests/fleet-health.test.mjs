import test from 'node:test'
import assert from 'node:assert/strict'
import { adaptiveAudio, rating, safeQuality } from '../src/state/linkQuality.ts'

test('No identifiers, timestamp, imported strings or missing metrics in scores',()=>{
 const row={phone:'fixture-private',at:123456789,codec:'fixture-private',delay:50,loss:0,jitter:10}
 assert.deepEqual(safeQuality([row]),[{delay:50,loss:0,jitter:10,score:95}])
 assert.equal(rating({...row,loss:null}),null)
 assert.equal(safeQuality([{...row,delay:'fixture-private'}])[0].score,null)
 assert.equal(safeQuality(Array(30).fill(row)).length,20)
})
test('Audio adaptation waits for sustained deterioration and recovery',async()=>{
 const adapt=adaptiveAudio(), caps=[]
 const sender={track:{kind:'audio'},getParameters:()=>({encodings:[{maxBitrate:42000}]}),setParameters:async p=>caps.push(p.encodings[0].maxBitrate)}
 const rx={track:{kind:'audio'},jitterBufferTarget:null}
 const pc={getSenders:()=>[sender],getReceivers:()=>[rx]}
 const bad={jitter:50,delay:100,loss:2},good={jitter:4,delay:110,loss:0}
 for(let i=0;i<2;i++)await adapt(pc,bad)
 assert.equal(caps.length,0)
 await adapt(pc,bad)
 assert.deepEqual(caps,[24000])
 assert.equal(rx.jitterBufferTarget,80)
 for(let i=0;i<9;i++)await adapt(pc,good)
 assert.equal(caps.length,1)
 await adapt(pc,good)
 assert.deepEqual(caps,[24000,42000])
 assert.equal(rx.jitterBufferTarget,null)
})
