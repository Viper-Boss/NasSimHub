import { expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import CommunicationTimeline from '../src/components/CommunicationTimeline.vue'

const { history, get } = vi.hoisted(()=>({ history:vi.fn(), get:vi.fn() }))
vi.mock('../src/api/client',()=>({ fixtureMode:false, get }))
vi.mock('../src/api/hubExtras',()=>({ hubBase:'/hub' }))
vi.mock('../src/api/forwarding',()=>({ history }))
vi.mock('../src/state/workspace',()=>({ bootstrapResource:{data:null},lineLabel:vi.fn() }))

it('combines seconds and milliseconds, filters and tolerates an unavailable source',async()=>{
  get.mockImplementation(async(path:string)=>path.endsWith('/activity') ? {items:[
    {kind:'sms',action:'received',at:1000},{kind:'calls',action:'missed',at:4000}
  ]} : {items:[{status:'success',finished:3000,to:'v1.222'}]})
  history.mockResolvedValueOnce({rows:[{created:2,state:'sent',target:'not-shown'}]})
  const wrapper=mount(CommunicationTimeline,{props:{events:[{level:'ok',at:5000,text:'restored'}],readAt:0},
    global:{plugins:[createI18n({legacy:false,locale:'en'})]}})
  try {
    await flushPromises()
    expect(wrapper.findAll('li b').map(el=>el.text())).toEqual(['Health & alerts','Calls','Updates','Forwarding','SMS'])
    expect(wrapper.text()).not.toContain('not-shown')
    expect(history).toHaveBeenCalledWith()
    await wrapper.findAll('button')[3]!.trigger('click')
    expect(wrapper.findAll('li')).toHaveLength(1)
    history.mockRejectedValueOnce(new Error('private'))
    await wrapper.get('button[aria-label]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[role=status]').text()).toContain('unavailable')
    expect(wrapper.get('li').text()).toContain('SMS received')
    expect(wrapper.emitted('refresh')).toHaveLength(1)
    history.mockResolvedValueOnce({rows:[]})
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(wrapper.emitted('refresh')).toHaveLength(2)
    expect(wrapper.find('[role=status]').exists()).toBe(false)
  } finally {wrapper.unmount()}
})
