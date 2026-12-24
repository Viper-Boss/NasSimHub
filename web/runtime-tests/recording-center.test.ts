import { afterEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import RecordingPlayer from '../src/components/RecordingPlayer.vue'
import messages from '../src/i18n/locales/zh-CN'
import { matchingNotes, monthQuery, peaks } from '../src/utils/recordingCenter'

it('shows actual channel peaks including negative peaks, short clips and silence', () => {
  expect(peaks([Float32Array.of(-0.5,0,0,0),Float32Array.of(0,0,0,1)],2)).toEqual([50,100])
  expect(peaks([Float32Array.of(0)])).toEqual([0])
  expect(peaks([])).toEqual([])
})

it('finds segment-bound notes only and never treats a voicemail as a recording', () => {
  const base={call:'abc',source:'recording',at:1,summary:'',transcript:'Abc def'}
  const a={...base,segment:'A'}
  expect(matchingNotes([base,a,{...base,segment:'B',transcript:'different'}],' ABC ')).toEqual([a])
  expect(monthQuery('2026-07','  Aiko ')).toBe('@2026-07 Aiko')
  expect(monthQuery('','  ')).toBe('')
})

enableAutoUnmount(afterEach)
afterEach(() => vi.unstubAllGlobals())

it('keeps seek and speed controls usable and clears decoded peaks after switching recordings', async () => {
  const fetchAudio = vi.fn(async () => new Response(Uint8Array.of(1,2), {headers:{'Content-Length':'2'}}))
  vi.stubGlobal('fetch',fetchAudio)
  vi.stubGlobal('OfflineAudioContext',class {
    async decodeAudioData() {
      return { numberOfChannels:1, getChannelData:() => Float32Array.of(0.1,0.4) }
    }
  })
  const wrapper = mount(RecordingPlayer, {
    props:{src:'/first.ogg'},
    global:{plugins:[createI18n({ legacy:false,locale:'zh-CN',messages:{'zh-CN':messages} })]}
  })
  const audio = wrapper.get('audio')
  Object.defineProperty(audio.element, 'duration', {value:20,configurable:true})
  await audio.trigger('loadedmetadata')
  const controls=wrapper.findAll('.recording-tools button')
  await controls[0]!.trigger('click')
  expect(audio.element.playbackRate).toBe(1.25)
  expect(fetchAudio).not.toHaveBeenCalled()
  await controls[1]!.trigger('click')
  await flushPromises()
  expect(fetchAudio).toHaveBeenCalledWith('/first.ogg',expect.objectContaining({mode:'same-origin',cache:'no-store',redirect:'error'}))
  expect(wrapper.findAll('.peak-bars i')).toHaveLength(2)
  await wrapper.get('input[type=range]').setValue('8')
  expect(audio.element.currentTime).toBe(8)
  expect(wrapper.findAll('.peak-bars .played')).toHaveLength(1)
  await wrapper.setProps({src:'/second.ogg'})
  expect(wrapper.find('.peak-bars').exists()).toBe(false)
  Object.defineProperty(audio.element,'duration',{value:901})
  await audio.trigger('loadedmetadata')
  await wrapper.findAll('.recording-tools button')[1]!.trigger('click')
  expect(fetchAudio).toHaveBeenCalledTimes(1)
})
