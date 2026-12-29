import { afterEach, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { pcmStats, interruptionClock, readPath } from '../src/utils/mediaPath'
import { audioState, initializeAudioDevices, shutdownAudioDevices, setSelectedAudioInput,
  setSelectedAudioOutput, startMicrophoneTest, stopMicrophoneTest } from '../src/state/audio'
import { useSpeakerTest, testWave } from '../src/state/speakerTest'

const valid = {frames:42,gaps:1,gap_ms:500,current_ms:0}

it('retains only numeric PCM counters and separates transport gaps from blocked playback',()=>{
  const next=interruptionClock()
  next(0,true,false)
  next(160,false,true)
  expect(next(320,false,true)).toEqual({local:160,transport:160})
  expect(next(40320,false,false)).toEqual({local:160,transport:160})
  const sample={capture:valid,playback:valid,dropped:0,threshold_ms:200}
  expect(pcmStats({...sample,phone:'secret',capture:{...valid,payload:'secret'}})).toEqual(sample)
  expect(pcmStats({...sample,capture:{...valid,current_ms:580}})).toBeUndefined()
  expect(readPath({local:-2,transport:0,pcm:sample})).toBeUndefined()
})

afterEach(()=>{
  shutdownAudioDevices()
  setSelectedAudioInput('')
  setSelectedAudioOutput('')
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

it('uses the selected output, stops pending routing, and never sends the test signal to the microphone',async()=>{
  const wav=new DataView(await testWave().arrayBuffer())
  expect(wav.getUint32(24,true)).toBe(16000)
  expect(wav.getUint32(40,true)).toBe(25600)
  expect(wav.getInt16(44,true)).toBe(0)
  const play=vi.fn(async()=>{})
  const pause=vi.fn()
  const setSinkId=vi.fn(async(_id:string)=>{})
  const getUserMedia=vi.fn()
  vi.stubGlobal('navigator',{mediaDevices:{getUserMedia}})
  vi.stubGlobal('Audio',class { play=play;pause=pause;setSinkId=setSinkId;removeAttribute(){} })
  vi.spyOn(URL,'createObjectURL').mockReturnValue('blob:local')
  const release=vi.spyOn(URL,'revokeObjectURL').mockImplementation(()=>{})
  audioState.devicesStatus='ready'
  audioState.outputs=[{deviceId:'headphones'} as MediaDeviceInfo]
  audioState.outputSelectionSupported=true
  setSelectedAudioOutput('headphones')
  expect(localStorage.getItem('modemdeck.audio.output-device')).toBe('headphones')
  const test=useSpeakerTest()
  const pending=test.toggle()
  test.stop()
  await pending
  expect(play).not.toHaveBeenCalled()
  expect(release).toHaveBeenCalledWith('blob:local')
  await test.toggle()
  expect(setSinkId).toHaveBeenCalledWith('headphones')
  expect(play).toHaveBeenCalledTimes(1)
  expect(getUserMedia).not.toHaveBeenCalled()
  test.stop()
  audioState.outputs=[]
  await test.toggle()
  expect(test.status.value).toBe('failed')
  expect(play).toHaveBeenCalledTimes(1)
})

it('clears capture when permissions change and unregisters the listener on teardown',async()=>{
  const permission=Object.assign(new EventTarget(),{state:'granted'})
  const device=Object.assign(new EventTarget(),{enumerateDevices:async()=>[{kind:'audioinput',deviceId:'mic'}]})
  vi.stubGlobal('navigator',{permissions:{query:async()=>permission},mediaDevices:device})
  initializeAudioDevices()
  await flushPromises()
  permission.state='denied'
  permission.dispatchEvent(new Event('change'))
  await flushPromises()
  expect(audioState.microphoneAccessStatus).toBe('denied')
  permission.state='granted'
  permission.dispatchEvent(new Event('change'))
  await flushPromises()
  expect(audioState.microphoneAccessStatus).toBe('granted')
  shutdownAudioDevices()
  permission.state='denied'
  permission.dispatchEvent(new Event('change'))
  expect(audioState.microphoneAccessStatus).toBe('granted')
})

it('does not revive the old microphone when device selection changes during permission or context startup',async()=>{
  const stop=vi.fn()
  const track=Object.assign(new EventTarget(),{stop})
  const stream={getTracks:()=>[track],getAudioTracks:()=>[track]}
  vi.stubGlobal('navigator',{mediaDevices:{getUserMedia:async()=>stream}})
  let resume!:()=>void
  const analyser=vi.fn()
  vi.stubGlobal('AudioContext',class {
    resume(){return new Promise<void>(done=>{resume=done})}
    close(){}
    createAnalyser=analyser
  })
  const pending=startMicrophoneTest()
  await flushPromises()
  setSelectedAudioInput('new')
  resume()
  await pending
  expect(localStorage.getItem('modemdeck.audio.input-device')).toBe('new')
  expect(stop).toHaveBeenCalledOnce()
  expect(analyser).not.toHaveBeenCalled()
  expect(audioState.microphoneTestStatus).toBe('idle')
  stopMicrophoneTest()
})
