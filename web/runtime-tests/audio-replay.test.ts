import { it, expect, afterEach, vi } from 'vitest'
import { mount, enableAutoUnmount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import CallReplay from '../src/components/CallReplay.vue'
import { readTiming, replay, peaksAt } from '../src/utils/callReplay'
import { callRecordingState } from '../src/state/recording'
import { observeQuality, reports, clearReports, loadReports, type Report } from '../src/state/quality'

vi.mock('../src/state/session',()=>({sessionState:{userID:'test'}}))
enableAutoUnmount(afterEach)
afterEach(()=>{
  vi.useRealTimers()
  clearReports()
})
const report: Report = {
  at: 0, seconds: 6, issue:'', codec:'', path:'', jitter:null, loss:null, delay:null, interruptions:0,
  timing:{ setupMs:1200, spanMs:6060, recordingMs:1950, disconnectedMs:5000, recoveredMs:5500 },
  firstAudioMs:1375,
  history:{up:[2,null,7],down:[0,3,5],span:2,faults:{receiveStalled:4}}
}
it('normalizes browser answer and first sound separately from media-start offsets', async()=>{
  const events=replay(report)
  expect(events.known.map(e=>[e.kind,e.at])).toEqual([
    ['answered',0],['monitor',1200],['first',1375],['recording',3150],
    ['receiveStalled',5200],['disconnected',6200],['recovered',6700],['stop',7260]
  ])
  const wrapper=mount(CallReplay,{props:{report},global:{plugins:[createI18n({legacy:false,locale:'zh-CN'})]}})
  expect(wrapper.text()).toContain('首个非静音播放样本')
  await wrapper.findAll('li button')[4]!.trigger('click')
  expect(wrapper.get('output').text()).toBe('0:05.200')
  expect(wrapper.get('.scrub').text()).toContain('↓ 5%')
  await wrapper.get('input').setValue('400')
  expect(wrapper.get('.scrub').text()).toContain('↓ —')
  expect(peaksAt(report.history,0)).toEqual([2,0])
})
it('does not invent timestamps from old reports, absent audio, or storage with invalid offsets',()=>{
  const old=replay({...report,timing:undefined})
  expect(old.unknown.map(e=>e.kind)).toEqual(['answered','first','recording','disconnected','stop'])
  expect(old.known.at(-1)?.at).toBe(4000)
  expect(readTiming({setupMs:-1,spanMs:400,recordingMs:800,disconnectedMs:300,recoveredMs:200}))
    .toEqual({setupMs:null,spanMs:400,disconnectedMs:300})
  expect(readTiming({setupMs:100,spanMs:1e20})).toBeUndefined()
  expect(replay({...report,firstAudioMs:null}).unknown[0]?.kind).toEqual('first')
})
it('samples same-call recording and disconnect only and keeps identifiers out of saved reports',async()=>{
  vi.useFakeTimers()
  const state={callID:'call-private',inputLevel:0,inputRunning:true,muted:false,playbackBlocked:false}
  Object.assign(callRecordingState,{callID:'other',status:'ready',recordingStatus:'recording'})
  const peer={connectionState:'connected',getStats:async()=>new Map()}
  const stop=observeQuality(()=>peer as unknown as RTCPeerConnection,state,()=>[undefined,undefined],performance.now())
  await vi.advanceTimersByTimeAsync(320)
  callRecordingState.callID=state.callID
  peer.connectionState='disconnected'
  await vi.advanceTimersByTimeAsync(320)
  peer.connectionState='connected'
  await vi.advanceTimersByTimeAsync(320)
  stop()
  loadReports()
  expect(reports.value[0]?.timing).toMatchObject({setupMs:0,spanMs:960,recordingMs:480,disconnectedMs:480,recoveredMs:800})
  expect(sessionStorage.getItem('nsh.quality.v1.test')).not.toContain(state.callID)
})
