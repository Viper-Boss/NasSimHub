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
export function adaptiveAudio(){
  let poor=0,clear=0,limited=false
  let bitrate:number|undefined
  let target:number|null|undefined
  return async(pc:RTCPeerConnection,s:Link)=>{
    const bad=(s.loss??0)>3||(s.jitter??0)>40||(s.delay??0)>300
    const good=s.loss!=null&&s.loss<1&&s.jitter!=null&&s.jitter<25&&s.delay!=null&&s.delay<200
    poor=bad?poor+1:0
    clear=good?clear+1:0
    if(limited?clear<10:poor<3)return
    const reduce=!limited
    const sender=pc.getSenders?.().find(x=>x.track?.kind==='audio')
    const receiver=pc.getReceivers?.().find(x=>x.track?.kind==='audio') as (RTCRtpReceiver & {jitterBufferTarget?:number|null})|undefined
    if(!sender||!sender.getParameters||!sender.setParameters)return
    const parameters=sender.getParameters()
    if(parameters.encodings?.length!==1)return
    const encoding=parameters.encodings[0]
    if(!encoding)return
    if(reduce){
      bitrate=encoding.maxBitrate
      encoding.maxBitrate=Math.min(bitrate??24000,24000)
    }else if(bitrate==null)delete encoding.maxBitrate
    else encoding.maxBitrate=bitrate
    try{await sender.setParameters(parameters)}catch{return}
    limited=reduce
    poor=clear=0
    if(receiver&&'jitterBufferTarget' in receiver){
      try{
        if(reduce)target=receiver.jitterBufferTarget
        receiver.jitterBufferTarget=reduce?Math.max(80,target??0):target??null
      }catch{/* Browser retains its adaptive jitter buffer. */}
    }
  }
}
