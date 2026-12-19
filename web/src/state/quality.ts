import { adaptiveAudio, levelHistory, readHistory, type LevelHistory } from './linkQuality'
import { reactive, ref } from 'vue'
import { sessionState } from './session'

type Sample = { uplink?:{at:number;loss:number|null;jitter:number|null;delay:number|null}; rx:number|null; tx:number|null; lost:number; level:number|null; delay:number|null; jitter:number|null; codec:string; path:string }
export type Report = { history?:LevelHistory; at:number; seconds:number; codec:string; path:string; delay:number|null; jitter:number|null; loss:number|null; issue:string; interruptions:number }
function blank():Sample { return { rx:null, tx:null, lost:0, level:null, delay:null, jitter:null, codec:'', path:'' } }
const ms=(v?:number)=>Number.isFinite(v)?Math.round(v!*1000):null
export function decodeStats(stats:RTCStatsReport):Sample {
  const s=blank()
  let pair='', chosen='', codec=''
  stats.forEach(r=>{
    if (r.type==='transport' && r.selectedCandidatePairId) pair=r.selectedCandidatePairId
    if (r.type==='candidate-pair' && r.nominated && r.state==='succeeded') chosen=r.id
    if ((r.kind??r.mediaType)!=='audio') return
    if(r.type==='inbound-rtp'){
      s.rx=r.packetsReceived??null
      s.lost=Math.max(0,r.packetsLost??0)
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
export const quality=reactive({ ...blank(),active:false,muted:false,recording:false,blocked:false,issue:'',seconds:0,loss:null as number|null,up:[] as (number|null)[],down:[] as (number|null)[],interruptions:0 })
export const reports=ref<Report[]>([])
let owner=''
function key(){return 'nsh.quality.v1.'+sessionState.userID}
export function loadReports(){
  owner=key()
  try{const data=JSON.parse(sessionStorage.getItem(owner)??'[]');reports.value=Array.isArray(data)?data.filter(x=>x&&Number.isFinite(x.at)).slice(0,20).map(row=>({...row,history:readHistory(row.history)})):[]}catch{reports.value=[]}
}
export function clearReports(){reports.value=[];try{sessionStorage.removeItem(key())}catch{/* ephemeral */}}
type AudioState={muted:boolean;inputLevel:number;inputRunning:boolean;playbackBlocked:boolean}
export function diagnose(s:Sample,m:AudioState,noRx:number,noTx:number,loss:number|null){
  if(m.playbackBlocked)return '浏览器暂停了声音，请点恢复播放'
  if(!m.muted&&!m.inputRunning)return '麦克风音轨未运行，请检查输入设备'
  if(noRx>=4&&noTx>=4&&!m.muted)return '双向媒体停滞，请检查网络'
  if(noRx>=4)return '下行连续无新音频包，请检查远端或链路'
  if(noTx>=4&&!m.muted&&m.inputLevel>1)return '有输入但上行无新包，请检查发送链路'
  if((loss??0)>3||(s.jitter??0)>40||(s.delay??0)>300)return '链路波动，建议检查网络'
  return ''
}
export function observeQuality(getPeer:()=>RTCPeerConnection|undefined,m:AudioState,remote:()=>[AudioContext|undefined,MediaStream|undefined]){
  loadReports()
  const user=owner, started=Date.now()
  let stopped=false,busy=false,old:Sample|undefined,last:RTCPeerConnection|undefined
  let adapt=adaptiveAudio()
  const history=levelHistory()
  const elapsed=()=>Math.max(0,(Date.now()-started)/1000)
  let statsLevel:number|null=null,statsAt=0,lastFeedback=0
  let noRx=0,noTx=0,received=0,lost=0,delay=0,n=0,maxJitter:number|null=null
  Object.assign(quality,blank(),{active:true,muted:m.muted,recording:m.inputRunning,blocked:m.playbackBlocked,issue:'',up:[],down:[],loss:null,seconds:0,interruptions:0})
  async function sample(){
    const pc=getPeer()
    if(stopped||busy||!pc||pc.connectionState!=='connected')return
    busy=true
    try{
      const current=decodeStats(await pc.getStats())
      if(stopped||pc!==getPeer())return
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
      const reset=!old||rx===null||old.rx===null||rx<old.rx
      const r=rx===null?0:Math.max(0,rx-(reset?0:old?.rx??0))
      const l=rx===null?0:Math.max(0,current.lost-(reset?0:old?.lost??0))
      received+=r;lost+=l
      const issue=diagnose(current,m,noRx,noTx,r+l?100*l/(r+l):null)
      Object.assign(quality,current,{loss:received+lost?100*lost/(received+lost):null,issue})
      const feedback=current.uplink?.at!==old?.uplink?.at?current.uplink:undefined
      const seconds=elapsed()
      history.add(seconds,null,null)
      history.check('playbackBlocked',seconds,m.playbackBlocked,2)
      history.check('inputStopped',seconds,!m.inputRunning&&!m.muted,2)
      history.check('receiveStalled',seconds,noRx>=4,1)
      history.check('sendStalled',seconds,noTx>=4&&!m.muted&&m.inputRunning&&m.inputLevel>1,1)
      history.check('receiveLoss',seconds,(r+l>0&&100*l/(r+l)>3)||(current.jitter??0)>40)
      history.check('roundTrip',seconds,(current.delay??0)>300)
      if(feedback){
        if(now-lastFeedback>10000)history.check('sendLoss',seconds,false)
        lastFeedback=now
        history.check('sendLoss',seconds,(feedback.loss??0)>3||(feedback.jitter??0)>40)
      }
      old=current
      await adapt(pc,{delay:current.delay,jitter:current.jitter,loss:r+l?100*l/(r+l):null},feedback).catch(()=>{})
    }catch{if(!stopped)quality.issue='浏览器暂未提供媒体统计'}finally{busy=false}
  }
  void sample()
  const timer=setInterval(sample,1000)
  let source:MediaStreamAudioSourceNode|undefined,meter:AnalyserNode|undefined
  const wave=new Float32Array(512)
  const levels=setInterval(()=>{
    const [context,stream]=remote()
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
    quality.level=connected&&Date.now()-statsAt<2000?statsLevel:null
    if(connected&&meter&&context?.state==='running'&&stream?.getAudioTracks().some(t=>t.readyState==='live'&&!t.muted)){
      meter.getFloatTimeDomainData(wave)
      let peak=0
      for(const x of wave)peak=Math.max(peak,Math.abs(x))
      quality.level=Math.min(100,Math.round(peak*100))
    }
    quality.muted=m.muted
    quality.recording=m.inputRunning
    quality.blocked=m.playbackBlocked
    quality.seconds=Math.floor((Date.now()-started)/1000)
    const up=connected&&!m.muted&&m.inputRunning&&Number.isFinite(m.inputLevel)?m.inputLevel:null
    history.add(elapsed(),up,quality.level)
    for(const [points,v] of [[quality.up,up],[quality.down,quality.level]] as const){
      points.push(v); if(points.length>50)points.shift()
    }
  },160)
  return ()=>{
    if(stopped)return
    stopped=true;source?.disconnect();clearInterval(timer);clearInterval(levels)
    quality.active=false
    if(user!==key()||(!old&&!history.data.up.length))return
    const {codec,path,loss,interruptions}=quality
    const report={codec,path,loss,interruptions,seconds:Math.round((Date.now()-started)/1000),at:started,delay:n?Math.round(delay/n):null,jitter:maxJitter,issue:'',history:history.data}
    reports.value=[report,...reports.value].slice(0,20)
    try{sessionStorage.setItem(user,JSON.stringify(reports.value))}catch{/* session storage optional */}
  }
}
