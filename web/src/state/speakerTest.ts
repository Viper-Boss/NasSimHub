import { ref } from 'vue'
import { audioState, applySelectedAudioOutput, cancelSelectedAudioOutputApplication } from './audio'

// Two brief, quiet sine pulses. A local WAV stays out of the WebRTC pipeline.
export function testWave() {
  const rate = 16000
  const count = rate * 0.8
  const data = new DataView(new ArrayBuffer(44 + 2 * count))
  const text = (at:number, word:string) => {
    for(let i=0; i<word.length; i++)data.setUint8(at+i,word.charCodeAt(i))
  }
  text(0,'RIFF')
  data.setUint32(4,36+count*2,true)
  text(8,'WAVEfmt ')
  data.setUint32(16,16,true)
  data.setUint16(20,1,true)
  data.setUint16(22,1,true)
  data.setUint32(24,rate,true)
  data.setUint32(28,rate*2,true)
  data.setUint16(32,2,true)
  data.setUint16(34,16,true)
  text(36,'data')
  data.setUint32(40,count*2,true)
  for(let i=0; i<count; i++){
    const t=(i%(rate*.4))/rate
    const envelope=Math.max(0,Math.min(1,t/.025,(.30-t)/.035))
    const value=Math.sin(2*Math.PI*(i<rate*.4?440:660)*t)
    data.setInt16(44+2*i,Math.round(4000*value*envelope),true)
  }
  return new Blob([data.buffer],{type:'audio/wav'})
}

export function useSpeakerTest() {
  const status=ref<'idle'|'playing'|'failed'|'played'|'silent'>('idle')
  let current: HTMLAudioElement | undefined
  let timeout: number | undefined
  function stop(reason:typeof status.value='idle'){
    window.clearTimeout(timeout)
    const audio=current
    current=undefined
    if(audio) {
      cancelSelectedAudioOutputApplication(audio)
      audio.onended=audio.onerror=null
      audio.pause()
      URL.revokeObjectURL(audio.src)
      audio.removeAttribute('src')
    }
    status.value=reason
  }
  async function toggle(){
    if(current){ stop(); return }
    if(!audioState.callVolume){ stop('silent');return }
    status.value='playing'
    const audio=new Audio()
    current=audio
    const done=(reason:'failed'|'played')=>{ if(current===audio) stop(reason) }
    timeout=window.setTimeout(()=>done('failed'),5000)
    audio.onended=()=>done('played')
    audio.onerror=()=>done('failed')
    try {
      audio.volume=audioState.callVolume/100
      audio.src=URL.createObjectURL(testWave())
      if(!await applySelectedAudioOutput(audio)){done('failed');return}
      if(current===audio)await audio.play()
    } catch {done('failed')}
  }
  return {status,stop,toggle}
}
