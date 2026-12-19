import {describe,expect,it,vi} from 'vitest'
import {decodeStats,diagnose} from '../src/state/quality'
import {parseCarrierText,validBook,emptyRecord} from '../src/utils/simAssets'
import {processing,saveProcessing} from '../src/state/voiceProcessing'
vi.mock('../src/state/session',()=>({sessionState:{userID:'test'}}))
describe('Call diagnostics',()=>{
 it('reads the selected relay, transport clock and audio stats without persisting candidates',()=>{
  const rows=new Map<string,unknown>([
   ['src',{type:'inbound-rtp',kind:'audio',audioLevel:0.15,jitter:.021,packetsReceived:100,packetsLost:2,codecId:'codec'}],
   ['send',{type:'outbound-rtp',kind:'audio',packetsSent:95}],
   ['codec',{type:'codec',mimeType:'audio/opus',clockRate:48000}],
   ['transport',{type:'transport',selectedCandidatePairId:'pair'}],
   ['pair',{type:'candidate-pair',localCandidateId:'local',remoteCandidateId:'other',currentRoundTripTime:.105}],
   ['local',{type:'local-candidate',candidateType:'relay',address:'sensitive'}]
  ])
  const stats=decodeStats(rows as unknown as RTCStatsReport)
  expect(stats).toMatchObject({rx:100,tx:95,lost:2,jitter:21,delay:105,codec:'OPUS · 48 kHz',path:'TURN 中继',level:15})
  expect(JSON.stringify(stats)).not.toContain('sensitive')
  const audio={muted:false,playbackBlocked:false,inputLevel:20,inputRunning:true}
  expect(diagnose(stats,audio,4,0,0)).toContain('下行')
  expect(diagnose(stats,{...audio,muted:true},0,6,0)).toBe('')
  expect(diagnose(stats,{...audio,playbackBlocked:true},0,0,0)).toContain('浏览器')
 })
 it('keeps unknown values distinct from silence and respects browser processing options',()=>{
  expect(decodeStats(new Map() as unknown as RTCStatsReport).level).toBeNull()
  expect(saveProcessing({noiseSuppression:false,autoGainControl:true,echoCancellation:false})).toBe(true)
  expect(processing().noiseSuppression).toBe(false)
 })
})
describe('SIM plan',()=>{
 it('recognizes remaining allowances and explicit monthly spending only',()=>{
  expect(parseCarrierText('国内语音剩余 135 分钟，短信剩余12条，本月已消费39.50元')).toEqual({minutes:135,sms:12,bill:39.5})
  expect(parseCarrierText('您已充值100元，套餐包含1000分钟')).toBeNull()
  expect(parseCarrierText('验证码0000 本月已消费39元')).toBeNull()
 })
 it('accepts legacy records and rejects a partial quiet period',()=>{
  const card=emptyRecord('line:one')
  expect(validBook({cards:[card],stations:[]})).toBe(true)
  expect(validBook({cards:[{...card,quietStart:2}],stations:[]})).toBe(false)
 })
})
