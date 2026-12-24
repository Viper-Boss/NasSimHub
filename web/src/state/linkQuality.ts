type Link = {delay:number|null;jitter:number|null;loss:number|null}
const metric=(value:unknown,max=1e6)=>typeof value==='number'&&Number.isFinite(value)&&value>=0&&value<=max?value:null

export function rating(s:Link){
  if(s.delay==null||s.jitter==null||s.loss==null)return null
  return Math.max(0,Math.round(100-Math.max(0,s.delay-100)/10-s.jitter/2-s.loss*4))
}

// Only export fixed, numeric fields. Reports loaded from storage are untrusted.
export function safeQuality(rows:(Link & {concealment?:number|null;firstAudioMs?:number|null})[]){
  return rows.slice(0,20).map(r=>{
    const sample={delay:metric(r.delay),jitter:metric(r.jitter),loss:metric(r.loss,100)}
    return {...sample,score:rating(sample),
      ...('concealment' in r?{concealment:metric(r.concealment,100)}:{}),
      ...('firstAudioMs' in r?{firstAudioMs:metric(r.firstAudioMs,86400000)}:{})}
  })
}
function windowState(){
  let poor=0,clear=0
  return (s:Link,limited:boolean)=>{
    const bad=(s.loss??0)>3||(s.jitter??0)>40||(s.delay??0)>300
    const good=s.loss!=null&&s.loss<1&&s.jitter!=null&&s.jitter<25&&(s.delay==null||s.delay<200)
    poor=bad?poor+1:0
    clear=good?clear+1:0
    return limited?clear>=10:poor>=3
  }
}

// Remote receiver feedback describes our uplink. Local receive statistics
// control playout latency only, never the unrelated microphone bitrate.
export function adaptiveAudio(){
  const sendWindow=windowState(),receiveWindow=windowState()
  let limited=false,buffered=false
  let bitrate:number|undefined
  let target:number|null|undefined
  return async(pc:RTCPeerConnection,down:Link,up?:Link)=>{
    if(receiveWindow({...down,delay:null},buffered)){
      const receiver=pc.getReceivers?.().find(x=>x.track?.kind==='audio') as (RTCRtpReceiver & {jitterBufferTarget?:number|null})|undefined
      if(receiver&&'jitterBufferTarget' in receiver){
        try{
          if(!buffered)target=receiver.jitterBufferTarget
          receiver.jitterBufferTarget=buffered?target??null:Math.max(80,target??0)
          buffered=!buffered
        }catch{/* Browser retains its adaptive jitter buffer. */}
      }
    }
    if(!up||!sendWindow(up,limited))return
    const sender=pc.getSenders?.().find(x=>x.track?.kind==='audio')
    if(!sender?.getParameters||!sender.setParameters)return
    const parameters=sender.getParameters()
    if(parameters.encodings?.length!==1)return
    const encoding=parameters.encodings[0]
    if(!encoding)return
    if(!limited){
      bitrate=encoding.maxBitrate
      if(bitrate!=null&&bitrate<=24000)return
      encoding.maxBitrate=24000
    }else if(encoding.maxBitrate!==24000){
      limited=false
      return
    }else if(bitrate==null)delete encoding.maxBitrate
    else encoding.maxBitrate=bitrate
    try{await sender.setParameters(parameters)}catch{return}
    limited=!limited
  }
}

// Retain only peak percentages. Double bucket width for long calls so this
// stays bounded, including when the browser throttles background timers.
type Level = number | null
export const faultKeys = ['playbackBlocked','inputStopped','receiveStalled','sendStalled','receiveLoss','sendLoss','roundTrip'] as const
type Fault = typeof faultKeys[number]
export type LevelHistory = {
  span:number
  up:Level[]
  down:Level[]
  faults:Partial<Record<Fault,number>>
}
const peak=(a:Level,b:Level)=>a==null?b:b==null?a:Math.max(a,b)
function fold(list:Level[]){
  const merged:Level[]=[]
  for(let i=0;i<list.length;i+=2)merged.push(peak(list[i]??null,list[i+1]??null))
  return merged
}
export function levelHistory(){
  const data:LevelHistory={span:2,up:[],down:[],faults:{}}
  const consecutive:Partial<Record<Fault,number>>={}
  function add(seconds:number,up:Level,down:Level){
    if(!Number.isFinite(seconds)||seconds<0)return
    while(seconds>=data.span*60){
      data.span*=2
      data.up=fold(data.up)
      data.down=fold(data.down)
    }
    const slot=Math.floor(seconds/data.span)
    for(const [values,value] of [[data.up,up],[data.down,down]] as const){
      while(values.length<=slot)values.push(null)
      values[slot]=peak(values[slot]??null,metric(value,100))
    }
  }
  function check(name:Fault,seconds:number,condition:boolean,required=3){
    const count=condition?(consecutive[name]??0)+1:0
    consecutive[name]=count
    if(count>=required && data.faults[name]==null)data.faults[name]=Math.floor(seconds)
  }
  function reset(){
    for(const name of faultKeys)consecutive[name]=0
  }
  return {data,add,check,reset}
}

// Old reports have no history. Never trust arbitrary timeline keys or strings
// from sessionStorage, or synthesize missing observations with zeroes.
export function readHistory(raw:LevelHistory|undefined):LevelHistory|undefined{
  if(!raw||!Number.isSafeInteger(raw.span)||raw.span<2||
    !Array.isArray(raw.up)||!Array.isArray(raw.down)||raw.up.length!==raw.down.length||
    !raw.up.length||raw.up.length>60)return
  const faults:LevelHistory['faults']={}
  for(const name of faultKeys){
    const at=raw.faults?.[name]
    if(typeof at==='number'&&Number.isSafeInteger(at)&&at>=0&&at<raw.span*raw.up.length)faults[name]=at
  }
  return {span:raw.span,up:raw.up.map(v=>metric(v,100)),down:raw.down.map(v=>metric(v,100)),faults}
}
