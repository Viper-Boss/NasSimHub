import { afterEach, expect, it, vi } from 'vitest'
import { observeQuality, quality, reports } from '../src/state/quality'
import { safeQuality } from '../src/state/linkQuality'

vi.mock('../src/state/session',()=>({ sessionState:{ userID:'quality-test' } }))
afterEach(()=>vi.useRealTimers())

it('samples inbound loss and concealment by interval, preserves weighted totals across peers and never exports identity',async()=>{
  vi.useFakeTimers()
  const m={muted:false,inputLevel:10,inputRunning:true,playbackBlocked:false}
  const stats={type:'inbound-rtp',kind:'audio',packetsReceived:90,packetsLost:10,
    totalSamplesReceived:1000,concealedSamples:20,jitter:.009}
  const makePeer=()=>({connectionState:'connected',getStats:async()=>new Map([['audio',stats]])} as unknown as RTCPeerConnection)
  let pc=makePeer()
  const stop=observeQuality(()=>pc,m,()=>[undefined,undefined])
  await vi.advanceTimersByTimeAsync(1)
  expect(quality).toMatchObject({loss:10,concealment:2,firstAudioMs:null,jitter:9})
  stats.packetsReceived+=100
  stats.totalSamplesReceived+=2000
  await vi.advanceTimersByTimeAsync(1000)
  expect(quality).toMatchObject({loss:0,concealment:0})
  await vi.advanceTimersByTimeAsync(1000)
  expect(quality).toMatchObject({loss:null,concealment:null})
  pc=makePeer()
  Object.assign(stats,{packetsReceived:90,packetsLost:10,totalSamplesReceived:1000,concealedSamples:100})
  await vi.advanceTimersByTimeAsync(1000)
  expect(quality).toMatchObject({loss:10,concealment:10})
  Object.assign(stats,{packetsLost:undefined,concealedSamples:undefined})
  await vi.advanceTimersByTimeAsync(1000)
  expect(quality).toMatchObject({loss:null,concealment:null})
  stop()
  expect(reports.value[0]).toMatchObject({concealment:3,loss:100*20/300})
  expect(safeQuality(reports.value)[0]).toEqual({delay:null,jitter:9,loss:100*20/300,score:null,concealment:3,firstAudioMs:null})
  expect(vi.getTimerCount()).toBe(0)
})

it('times only non-silent playback after the browser sees an active call',async()=>{
  vi.useFakeTimers()
  const started=performance.now()
  await vi.advanceTimersByTimeAsync(340)
  const m={muted:false,inputLevel:0,inputRunning:true,playbackBlocked:true}
  let peak=0.1
  const stream={getAudioTracks:()=>[{readyState:'live',muted:false}]} as unknown as MediaStream
  const context={state:'running',createMediaStreamSource:()=>({connect(){},disconnect(){}}),
    createAnalyser:()=>({getFloatTimeDomainData:(data:Float32Array)=>data.fill(peak)})} as unknown as AudioContext
  const audio={srcObject:stream,volume:1,paused:false,muted:false,readyState:4}
  const peer={connectionState:'connected',getStats:async()=>new Map()} as unknown as RTCPeerConnection
  const stop=observeQuality(()=>peer,m,()=>[context,stream,audio as HTMLAudioElement],started)
  await vi.advanceTimersByTimeAsync(160)
  m.playbackBlocked=false
  audio.volume=0
  await vi.advanceTimersByTimeAsync(160)
  audio.volume=1
  peak=0
  await vi.advanceTimersByTimeAsync(160)
  expect(quality.firstAudioMs).toBeNull()
  peak=.1
  await vi.advanceTimersByTimeAsync(480)
  expect(quality.firstAudioMs).toBe(980)
  stop()
  expect(reports.value[0]?.firstAudioMs).toBe(980)
})
