type Link = {delay:number|null;jitter:number|null;loss:number|null}
const metric=(value:unknown,max=1e6)=>typeof value==='number'&&Number.isFinite(value)&&value>=0&&value<=max?value:null

export function rating(s:Link){
  if(s.delay==null||s.jitter==null||s.loss==null)return null
  return Math.max(0,Math.round(100-Math.max(0,s.delay-100)/10-s.jitter/2-s.loss*4))
}

// Only export fixed, numeric fields. Reports loaded from storage are untrusted.
export function safeQuality(rows:Link[]){
  return rows.slice(0,20).map(r=>{
    const sample={delay:metric(r.delay),jitter:metric(r.jitter),loss:metric(r.loss,100)}
    return {...sample,score:rating(sample)}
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
