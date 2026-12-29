import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { nextTick } from 'vue'
import { afterEach, expect, it, vi } from 'vitest'
import DailyPanel from '../src/components/daily/DailyPanel.vue'
import { mostRecent, type DailyRow } from '../src/components/daily/api'
import { panel } from '../src/components/daily/launch'
import { sessionState } from '../src/state/session'

const { request, push } = vi.hoisted(() => ({request: vi.fn(), push: vi.fn()}))
vi.mock('vue-router', () => ({useRouter: () => ({push})}))
vi.mock('../src/api/client', () => ({fixtureMode:false, writeJSON:request}))
vi.mock('../src/state/session', async () => {
  const { reactive } = await import('vue')
  return {sessionState:reactive({status:'authenticated',userID:'owner',role:'member',allowedLineIDs:['A']})}
})
vi.mock('../src/state/workspace', () => ({
  bootstrapResource:{data:{lines:[]}}, lineForKey:()=>null, capabilityReason:()=>true
}))
vi.mock('../src/components/followups/presentation',()=>({useStamp:()=>String}))

function open(mode:'notices'|'search') {
  sessionState.userID='owner'
  panel.value=mode
  return mount(DailyPanel,{global:{
    stubs:{OverlayDialog:{template:'<div><slot /></div>'}},
    plugins:[createI18n({legacy:false,locale:'en-US',missingWarn:false,fallbackWarn:false})]
  }})
}

afterEach(()=>{
  panel.value=''
  vi.useRealTimers()
  request.mockReset()
  push.mockReset()
})
const sms:DailyRow={kind:'sms',id:'1',line:'A',at:100,title:'Sender',token:'first'}
const missed:DailyRow={kind:'missed',id:'2',line:'A',at:101,title:'Caller',token:'second'}

it('chooses latest observed activity independently for every SIM',()=>{
  const rows=mostRecent([sms,{...sms,line:'B',at:200},{...sms,kind:'call',at:105},{...sms,line:'C',at:0}])
  expect(rows.get('A')?.kind).toBe('call')
  expect(rows.get('B')?.at).toBe(200)
  expect(rows.has('C')).toBe(false)
})

it('marks only the visible category and opens the matching original call',async()=>{
  const items=[sms,missed,{...sms,line:'B',title:'other line',token:'other'}]
  request.mockResolvedValueOnce({items}).mockResolvedValueOnce({items:[sms,{...missed,read:true}]})
  const view=open('notices')
  try {
    await flushPromises()
    expect(view.findAll('.item')).toHaveLength(2)
    expect(view.text()).not.toContain('other line')
    await view.findAll('.categories button')[2]!.trigger('click')
    await view.get('.tools > button:last-child').trigger('click')
    await flushPromises()
    expect(request.mock.lastCall?.[2]).toMatchObject({action:'notices',read:['second']})
    await view.get('.item').trigger('click')
    expect(push).toHaveBeenCalledWith({name:'calls',query:{selected:'2'}})
  } finally {view.unmount()}
})

it('discards out-of-order searches and closes on account changes',async()=>{
  vi.useFakeTimers()
  let resolveFirst!:(value:unknown)=>void
  request.mockReturnValueOnce(new Promise(resolve=>{resolveFirst=resolve})).mockResolvedValueOnce({items:[sms]})
  const view=open('search')
  try {
    await view.get('input').setValue('old')
    await vi.advanceTimersByTimeAsync(250)
    await view.get('input').setValue('new')
    await vi.advanceTimersByTimeAsync(250)
    expect(request.mock.calls[0]![4].aborted).toBe(true)
    resolveFirst({items:[missed]})
    await nextTick()
    await nextTick()
    expect(view.text()).toContain('Sender')
    expect(view.text()).not.toContain('Caller')
    sessionState.userID='other'
    await nextTick()
    expect(panel.value).toBe('')
    expect(view.find('.item').exists()).toBe(false)
  } finally {view.unmount()}
})
