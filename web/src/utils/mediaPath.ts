// Counts only observed interruptions, never silence or an unsampled tab.
type Cadence = {frames:number;gaps:number;gap_ms:number;current_ms:number}
export type PCMStats = {capture:Cadence;playback:Cadence;dropped:number;threshold_ms:number}
export type PathTiming = {local:number; transport:number;pcm?:PCMStats}

function counter(v:unknown):v is number {
  return typeof v==='number' && Number.isSafeInteger(v) && v>=0
}
function cadence(input:unknown):Cadence|undefined {
  const row=input as Cadence|undefined
  if (!row || !counter(row.frames)||!counter(row.gaps)||!counter(row.gap_ms)||
      !counter(row.current_ms)||row.current_ms>row.gap_ms) return
  return {frames:row.frames,gaps:row.gaps,gap_ms:row.gap_ms,current_ms:row.current_ms}
}

export function pcmStats(raw:unknown):PCMStats|undefined {
  const row=raw as PCMStats|undefined
  if (!row || !counter(row.dropped) || !counter(row.threshold_ms)) return
  const capture=cadence(row.capture),playback=cadence(row.playback)
  if (!capture || !playback) return
  return {capture,playback,dropped:row.dropped,threshold_ms:row.threshold_ms}
}

export function readPath(raw:PathTiming|undefined):PathTiming|undefined {
  if(!raw || !counter(raw.local) || !counter(raw.transport)) return
  return {local:raw.local,transport:raw.transport,pcm:pcmStats(raw.pcm)}
}

export function interruptionClock() {
  let previous=-1, local=false, transport=false
  const time:PathTiming={local:0,transport:0}
  return (at:number,localFault:boolean,networkFault:boolean)=>{
    const dt=at-previous
    // A long gap in the sampling timer may be background throttling.
    if(previous>=0 && dt>0 && dt<1000) {
      if(local)time.local+=dt
      if(transport)time.transport+=dt
    }
    previous=at
    local=localFault
    transport=networkFault
    return {...time}
  }
}
