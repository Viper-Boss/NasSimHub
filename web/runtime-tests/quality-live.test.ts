import { afterEach, expect, it, vi } from 'vitest'
import { observeQuality, quality, reports } from '../src/state/quality'
import { safeQuality } from '../src/state/linkQuality'

const { readMetrics }=vi.hoisted(()=>({readMetrics:vi.fn()}))
vi.mock('../src/api/client', async importOriginal=>({
  ...(await importOriginal<typeof import('../src/api/client')>()),fixtureMode:false,get:readMetrics
}))
vi.mock('../src/state/session',()=>({ sessionState:{ userID:'quality-test', status:'authenticated' } }))
afterEach(()=>vi.useRealTimers())

it('refreshes only the current PCM boundaries and excludes raw IDs from a saved report',async()=>{
  vi.useFakeTimers()
  const m={callID:'private-call-key',muted:false,inputLevel:0,inputRunning:true,playbackBlocked:false}
  const cadence={frames:12,gaps:1,gap_ms:300,current_ms:0}
  readMetrics.mockResolvedValueOnce({capture:cadence,playback:cadence,dropped:2,threshold_ms:200,extra:'private-value'})
    .mockRejectedValueOnce(new Error('offline'))
  const peer={connectionState:'connected',getStats:async()=>new Map()} as unknown as RTCPeerConnection
  const stop=observeQuality(()=>peer,m,()=>[undefined,undefined])
  try{
    await vi.advanceTimersByTimeAsync(180)
    expect(readMetrics).toHaveBeenCalledWith('/api/v1/calls/private-call-key/media?quality=1')
    expect(quality.links?.pcm?.capture.gap_ms).toBe(300)
    expect(JSON.stringify(quality.links)).not.toContain('private-')
    await vi.advanceTimersByTimeAsync(3100)
    expect(quality.links?.pcm).toBeUndefined()
  }finally{stop()}
  expect(JSON.stringify(reports.value)).not.toContain('private-')
  await vi.advanceTimersByTimeAsync(6000)
  expect(readMetrics).toHaveBeenCalledTimes(2)
})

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
