import { callRecordingState } from './recording'
import { readTiming, type MediaTiming } from '../utils/callReplay'
import { soundMeter, type DuplexReadings } from '../utils/voiceLevels'
import { adaptiveAudio, levelHistory, readHistory, type LevelHistory } from './linkQuality'
import { reactive, ref } from 'vue'
import { sessionState } from './session'
import { get, fixtureMode } from '../api/client'
import { interruptionClock, pcmStats, readPath, type PathTiming } from '../utils/mediaPath'

type Sample = {
  uplink?:{at:number;loss:number|null;jitter:number|null;delay:number|null}
  rx:number|null; tx:number|null; lost:number|null; level:number|null
  delay:number|null; jitter:number|null; codec:string; path:string
  concealed:number|null; samples:number|null
}
export type Report = { links?:PathTiming; sound?:DuplexReadings; timing?:MediaTiming; history?:LevelHistory; at:number; seconds:number; codec:string; path:string; delay:number|null; jitter:number|null; loss:number|null; concealment?:number|null; firstAudioMs?:number|null; issue:string; interruptions:number }
function blank():Sample { return { rx:null, tx:null, lost:null, level:null, delay:null, jitter:null, codec:'', path:'', concealed:null, samples:null } }
const ms=(v?:number)=>Number.isFinite(v)&&v!>=0?Math.round(v!*1000):null
const count=(v:unknown)=>typeof v==='number'&&Number.isSafeInteger(v)&&v>=0?v:null

// RTC counters are cumulative per peer. Use deltas for the live window and
// weight the report by samples, not by the number of polling intervals.
function ratio() {
  let bad=0,total=0
  let previous:{bad:number;total:number}|undefined
  return {
    sample(b:number|null,t:number|null,newPeer:boolean) {
      if(newPeer)previous=undefined
      if(b==null||t==null||b>t)return null
      const reset=!previous||t<previous.total||b<previous.bad
      const deltaTotal=t-(reset?0:previous!.total)
      const deltaBad=b-(reset?0:previous!.bad)
      previous={bad:b,total:t}
      if(deltaTotal<=0||deltaBad>deltaTotal)return null
      bad+=deltaBad
      total+=deltaTotal
      return 100*deltaBad/deltaTotal
    },
    overall:()=>total?100*bad/total:null
  }
}
export function decodeStats(stats:RTCStatsReport):Sample {
  const s=blank()
  let pair='', chosen='', codec=''
  stats.forEach(r=>{
    if (r.type==='transport' && r.selectedCandidatePairId) pair=r.selectedCandidatePairId
    if (r.type==='candidate-pair' && r.nominated && r.state==='succeeded') chosen=r.id
    if ((r.kind??r.mediaType)!=='audio') return
    if(r.type==='inbound-rtp'){
      s.rx=count(r.packetsReceived)
      s.lost=Number.isSafeInteger(r.packetsLost)?Math.max(0,r.packetsLost):null
      s.concealed=count(r.concealedSamples)
      s.samples=count(r.totalSamplesReceived)
      s.jitter=ms(r.jitter)
      s.level=Number.isFinite(r.audioLevel)&&r.audioLevel>=0&&r.audioLevel<=1?Math.round(100*r.audioLevel):null
      codec=r.codecId||codec
    }
    if(r.type==='outbound-rtp'){s.tx=r.packetsSent??null;codec=codec||r.codecId}
    if(r.type==='remote-inbound-rtp'){
      s.delay=ms(r.roundTripTime)
      if(Number.isFinite(r.timestamp))s.uplink={at:r.timestamp,delay:s.delay,jitter:ms(r.jitter),
        loss:Number.isFinite(r.fractionLost)&&r.fractionLost>=0&&r.fractionLost<=1?100*r.fractionLost:null}
    }
  })
  const link=stats.get(pair||chosen)
  if(link){
    const local=stats.get(link.localCandidateId)?.candidateType,remote=stats.get(link.remoteCandidateId)?.candidateType
    s.path=local==='relay'||remote==='relay'?'TURN 中继':local&&remote?'点对点直连':''
    s.delay=ms(link.currentRoundTripTime)??s.delay
  }
  const c=stats.get(codec)
  if(c?.mimeType)s.codec=String(c.mimeType).split('/').pop()!.toUpperCase()+(c.clockRate?' · '+c.clockRate/1000+' kHz':'')
  return s
}
const emptyMetrics=()=>({links:undefined as PathTiming|undefined,loss:null as number|null,concealment:null as number|null,firstAudioMs:null as number|null})
export const quality=reactive({sound:undefined as DuplexReadings|undefined, ...blank(),...emptyMetrics(),active:false,muted:false,recording:false,blocked:false,issue:'',seconds:0,up:[] as (number|null)[],down:[] as (number|null)[],interruptions:0 })
export const reports=ref<Report[]>([])
let owner=''
function key(){return 'nsh.quality.v1.'+sessionState.userID}
export function loadReports(){
  owner=key()
  try{const data=JSON.parse(sessionStorage.getItem(owner)??'[]');reports.value=Array.isArray(data)?data.filter(x=>x&&Number.isFinite(x.at)).slice(0,20).map(row=>({...row,timing:readTiming(row.timing),history:readHistory(row.history),links:readPath(row.links)})):[]}catch{reports.value=[]}
}
export function clearReports(){reports.value=[];try{sessionStorage.removeItem(key())}catch{/* ephemeral */}}
type AudioState={callID?:string;muted:boolean;inputLevel:number;inputRunning:boolean;playbackBlocked:boolean}
export function diagnose(s:Sample,m:AudioState,noRx:number,noTx:number,loss:number|null){
  if(m.playbackBlocked)return '浏览器暂停了声音，请点恢复播放'
  if(!m.muted&&!m.inputRunning)return '麦克风音轨未运行，请检查输入设备'
  if(noRx>=4&&noTx>=4&&!m.muted)return '双向媒体停滞，请检查网络'
  if(noRx>=4)return '下行连续无新音频包，请检查远端或链路'
  if(noTx>=4&&!m.muted&&m.inputLevel>1)return '有输入但上行无新包，请检查发送链路'
  if((loss??0)>3||(s.jitter??0)>40||(s.delay??0)>300)return '链路波动，建议检查网络'
  return ''
}
export function observeQuality(getPeer:()=>RTCPeerConnection|undefined,m:AudioState,remote:()=>[AudioContext|undefined,MediaStream|undefined,HTMLAudioElement?,AnalyserNode?],activeAt?:number){
  loadReports()
  const user=owner, started=Date.now(), observed=performance.now()
  const callID = m.callID
  const timing: MediaTiming = {
    setupMs: activeAt === undefined ? null : Math.round(observed - activeAt),
    spanMs: 0
  }
  const clock = () => Math.max(0, Math.round(performance.now() - observed))
  function milestones() {
    const at = clock()
    const peer = getPeer()
    if (callID && callID === callRecordingState.callID &&
        callRecordingState.status === 'ready' && callRecordingState.recordingStatus === 'recording')
      timing.recordingMs ??= at
    if (peer && ['disconnected','failed'].includes(peer.connectionState))
      timing.disconnectedMs ??= at
    if (timing.disconnectedMs !== undefined && peer?.connectionState === 'connected')
      timing.recoveredMs ??= at
  }
  milestones()
  let stopped=false,busy=false,old:Sample|undefined,last:RTCPeerConnection|undefined
  let adapt=adaptiveAudio()
  const history=levelHistory()
  const elapsed=()=>clock()/1000
  let statsLevel:number|null=null,statsAt=0,lastFeedback=0
  const packets=ratio(),samples=ratio()
  const clockFaults=interruptionClock()
  let pcm:PathTiming['pcm'], readingPCM=false,lastPCM=-Infinity
  async function probePCM() {
    if(!callID || sessionState.status!=='authenticated'||fixtureMode||readingPCM||user!==key())return
    readingPCM=true
    try {
      const row=await get('/api/v1/calls/'+encodeURIComponent(callID)+'/media?quality=1')
      if(!stopped && user===key() && callID===m.callID) {
        pcm=pcmStats(row)
        lastPCM=clock()
      }
    } catch { pcm=undefined } finally { readingPCM=false }
  }
  void probePCM()
  const pcmTimer=setInterval(probePCM,3000)
  let noRx=0,noTx=0,delay=0,n=0,maxJitter:number|null=null
  Object.assign(quality,blank(),emptyMetrics(),{sound:undefined,active:true,muted:m.muted,recording:m.inputRunning,blocked:m.playbackBlocked,issue:'',up:[],down:[],seconds:0,interruptions:0})
  async function sample(){
    const pc=getPeer()
    if(stopped||busy||!pc||pc.connectionState!=='connected')return
    busy=true
    try{
      const current=decodeStats(await pc.getStats())
      if(stopped||pc!==getPeer()||pc.connectionState!=='connected')return
      if(pc!==last){if(last)quality.interruptions++;last=pc;adapt=adaptiveAudio();old=undefined;noTx=noRx=0}
      const now=Date.now()
      const contiguous=now-statsAt<=2500 && Boolean(old)
      if(!contiguous)history.reset()
      statsLevel=current.level
      statsAt=now
      if(current.delay!==null){delay+=current.delay;n++}
      if(current.jitter!==null)maxJitter=Math.max(maxJitter??0,current.jitter)
      const rx=current.rx,tx=current.tx
      noRx=contiguous&&rx!==null&&rx===old?.rx?noRx+1:0
      noTx=contiguous&&tx!==null&&tx===old?.tx&&!m.muted&&m.inputRunning&&m.inputLevel>1?noTx+1:0
      const loss=packets.sample(current.lost,rx==null||current.lost==null?null:rx+current.lost,!old)
      // totalSamplesReceived already includes concealed samples.
      const concealment=samples.sample(current.concealed,current.samples,!old)
      const issue=diagnose(current,m,noRx,noTx,loss)
      Object.assign(quality,current,{loss,concealment,issue})
      const feedback=current.uplink?.at!==old?.uplink?.at?current.uplink:undefined
      const seconds=elapsed()
      history.add(seconds,null,null)
      history.check('playbackBlocked',seconds,m.playbackBlocked,2)
      history.check('inputStopped',seconds,!m.inputRunning&&!m.muted,2)
      history.check('receiveStalled',seconds,noRx>=4,1)
      history.check('sendStalled',seconds,noTx>=4&&!m.muted&&m.inputRunning&&m.inputLevel>1,1)
      history.check('receiveLoss',seconds,(loss??0)>3||(current.jitter??0)>40)
      history.check('roundTrip',seconds,(current.delay??0)>300)
      if(feedback){
        if(now-lastFeedback>10000)history.check('sendLoss',seconds,false)
        lastFeedback=now
        history.check('sendLoss',seconds,(feedback.loss??0)>3||(feedback.jitter??0)>40)
      }
      old=current
      await adapt(pc,{delay:current.delay,jitter:current.jitter,loss},feedback).catch(()=>{})
    }catch{if(!stopped)quality.issue='浏览器暂未提供媒体统计'}finally{busy=false}
  }
  void sample()
  const timer=setInterval(sample,1000)
  let source:MediaStreamAudioSourceNode|undefined,meter:AnalyserNode|undefined
  const wave=new Float32Array(512)
  const txWave=new Float32Array(1024)
  const inputMeter=soundMeter(),outputMeter=soundMeter()
  let upLoss:number|null=null,upJitter:number|null=null
  const levels=setInterval(()=>{
    milestones()
    const [context,stream,audio,localMeter]=remote()
    let measured=false
    if(source&&(source.context!==context||source.mediaStream!==stream)){
      source.disconnect();source=undefined;meter=undefined
    }
    if(context&&stream&&context.state==='running'&&!source&&stream.getAudioTracks().length){
      try{
        // Measure the existing receive stream without opening a second playback path.
        source=context.createMediaStreamSource(stream)
        meter=context.createAnalyser();meter.fftSize=wave.length
        source.connect(meter)
      }catch{source?.disconnect();meter=undefined;source=undefined}
    }
    const connected=getPeer()?.connectionState==='connected'
    const nowMS=clock()
    const fresh=Date.now()-statsAt<=2500
    quality.links={...clockFaults(nowMS,m.playbackBlocked||(!m.muted&&!m.inputRunning),
      !connected || (fresh && (noRx>=4 || (noTx>=4 && !m.muted)))),
      pcm:nowMS-lastPCM<6500?pcm:undefined}
    if(!connected||Date.now()-statsAt>2500){
      quality.loss=quality.concealment=quality.delay=quality.jitter=null
    }
    quality.level=connected&&Date.now()-statsAt<2000?statsLevel:null
    if(connected&&meter&&context?.state==='running'&&stream?.getAudioTracks().some(t=>t.readyState==='live'&&!t.muted)){
      meter.getFloatTimeDomainData(wave)
      measured=true
      let peak=0
      for(const x of wave)peak=Math.max(peak,Math.abs(x))
      quality.level=Math.min(100,Math.round(peak*100))
      // Never infer audibility from signalling, RTP arrival or an autoplay
      // promise. Observe non-silence only while this stream is playing.
      if(quality.firstAudioMs===null&&activeAt!==undefined&&peak>=0.005&&
          !m.playbackBlocked&&audio?.srcObject===stream&&!audio.paused&&!audio.muted&&
          audio.volume>0&&audio.readyState>=2){
        quality.firstAudioMs=Math.max(0,Math.round(performance.now()-activeAt))
      }
    }
    quality.muted=m.muted
    quality.recording=m.inputRunning
    quality.blocked=m.playbackBlocked
    quality.seconds=Math.floor(elapsed())
    const up=connected&&!m.muted&&m.inputRunning&&Number.isFinite(m.inputLevel)?m.inputLevel:null
    const at=performance.now()
    let input=false
    if(up!==null&&localMeter&&context?.state==='running'){
      try{localMeter.getFloatTimeDomainData(txWave);input=true}catch{/* device switch */}
    }
    const feedback=connected&&Date.now()-lastFeedback<10000?old?.uplink:undefined
    if(feedback?.loss!=null)upLoss=Math.max(upLoss??0,feedback.loss)
    if(feedback?.jitter!=null)upJitter=Math.max(upJitter??0,feedback.jitter)
    quality.sound={up:inputMeter(input?txWave:null,at),down:outputMeter(measured?wave:null,at),
      upLoss:feedback?.loss??null,upJitter:feedback?.jitter??null}
    history.add(elapsed(),up,quality.level)
    for(const [points,v] of [[quality.up,up],[quality.down,quality.level]] as const){
      points.push(v); if(points.length>50)points.shift()
    }
  },160)
  return ()=>{
    if(stopped)return
    stopped=true;source?.disconnect();clearInterval(timer);clearInterval(levels);clearInterval(pcmTimer)
    quality.active=false
    if(user!==key()||(!old&&!history.data.up.length))return
    const {codec,path,firstAudioMs,interruptions}=quality
    timing.spanMs=clock()
    const report={sound:quality.sound?{...quality.sound,upLoss,upJitter}:undefined,timing,codec,path,loss:packets.overall(),concealment:samples.overall(),firstAudioMs,interruptions,seconds:Math.round(elapsed()),at:started,delay:n?Math.round(delay/n):null,jitter:maxJitter,issue:'',history:history.data}
    reports.value=[{...report,links:readPath(quality.links)},...reports.value].slice(0,20)
    try{sessionStorage.setItem(user,JSON.stringify(reports.value))}catch{/* session storage optional */}
  }
}
