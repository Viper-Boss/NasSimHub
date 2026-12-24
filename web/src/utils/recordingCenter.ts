import type { HubNote } from '../api/hubOps'

export function peaks(channels: readonly Float32Array[], bars=96) {
  const length=channels[0]?.length ?? 0
  if (!length || bars<1) return []
  const count=Math.min(length,bars)
  const values:number[]=[]
  for (let index=0;index<count;index++) {
    let peak=0
    const start=Math.floor(index*length/count)
    const end=Math.floor((index+1)*length/count)
    for (const channel of channels) {
      for(let i=start;i<end;i++) peak=Math.max(peak,Math.abs(channel[i] ?? 0))
    }
    values.push(peak)
  }
  const normal=Math.max(0.01,...values)
  return values.map(peak=>Math.round(100*peak/normal))
}

// Only the selected recording is decoded. Long calls retain the native
// seek timeline instead of expanding hours of audio into client memory.
export async function waveform(src:string,signal:AbortSignal) {
  const limit=12*1024*1024
  const result=await fetch(src,{signal,credentials:'same-origin',mode:'same-origin',cache:'no-store',redirect:'error'})
  const size=Number(result.headers.get('content-length'))
  if (!result.ok || !size || size>limit) {
    await result.body?.cancel()
    return []
  }
  const bytes=await result.arrayBuffer()
  if (signal.aborted || bytes.byteLength>limit) return []
  const decoder=new OfflineAudioContext(1,1,8000)
  const audio=await decoder.decodeAudioData(bytes)
  if (signal.aborted) return []
  return peaks(Array.from({length:audio.numberOfChannels},(_,i)=>audio.getChannelData(i)))
}

export function matchingNotes(notes: HubNote[], query: string) {
  const q=query.trim().toLowerCase()
  return notes.filter(n=>n.segment && n.call && n.transcript && n.transcript.toLowerCase().includes(q))
}

export function monthQuery(month:string, value:string) {
  return [month?'@'+month:'', value.trim()].filter(Boolean).join(' ')
}
