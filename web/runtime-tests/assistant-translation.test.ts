import {expect,it,vi,afterEach} from 'vitest'
import {mount,flushPromises} from '@vue/test-utils'
import {createI18n} from 'vue-i18n'
import AiTranslation from '../src/components/AiTranslation.vue'

const send=vi.hoisted(()=>vi.fn())
const confirm=vi.hoisted(()=>vi.fn())
vi.mock('../src/api/client',()=>({writeJSON:send}))
vi.mock('../src/state/session',()=>({sessionState:{userID:'member',allowedLineIDs:['a']}}))
vi.mock('../src/state/confirmation',()=>({requestConfirmation:confirm}))
const state={preferences:{lines:['a'],external:true},version:'a1',provider_version:'v1',local:false,service:{base:'https://model.invalid/v1'}}
const open=async()=>{
 const ui=mount(AiTranslation,{props:{lineId:'a',text:'Good morning',kind:'sms'},global:{plugins:[createI18n({legacy:false,locale:'zh-CN'})],stubs:{RouterLink:true}}})
 await ui.get('button').trigger('click')
 return ui
}
afterEach(()=>{send.mockReset();confirm.mockReset()})
it('never sends a text to the translator when external consent is declined',async()=>{
 send.mockResolvedValue(state);confirm.mockResolvedValue(false)
 const ui=await open()
 await ui.get('.actions > button').trigger('click');await flushPromises()
 expect(confirm).toHaveBeenCalledOnce()
 expect(send).toHaveBeenCalledTimes(1)
 expect(send.mock.calls[0]?.[2]).toEqual({action:'read'})
 ui.unmount()
})
it('switches between the source and the local result, clears it when the line changes',async()=>{
 send.mockResolvedValueOnce({...state,local:true}).mockResolvedValueOnce({text:'早上好'})
 const ui=await open()
 await ui.get('.actions > button').trigger('click');await flushPromises()
 expect(confirm).not.toHaveBeenCalled()
 expect(ui.text()).toContain('早上好')
 expect(send.mock.calls[1]?.[2]).toMatchObject({action:'translate',line:'a',provider_version:'v1',version:'a1',confirm:false})
 await ui.get('.actions > button:last-child').trigger('click')
 expect(ui.text()).toContain('Good morning')
 await ui.setProps({lineId:'b'})
 expect(ui.text()).toBe('')
 ui.unmount()
})
