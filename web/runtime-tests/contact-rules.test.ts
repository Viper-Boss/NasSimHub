import { it, expect, vi } from 'vitest'
import { ref, nextTick, effectScope } from 'vue'
import { chooseRule, validDialPrefix } from '../src/utils/dialRules'
import { contactPages, contactPrimaryLabel, duplicateGroups, previewMerge } from '../src/utils/contactReview'
import { ruleBook, ruleState, useDialRules } from '../src/state/dialRules'
import type { Contact } from '../src/api/types'

vi.mock('../src/state/workspace', () => ({ bootstrapResource: {data:null} }))
vi.mock('../src/state/session', () => ({sessionState:{status:'authenticated',userID:'tester'}}))
vi.mock('../src/api/client', () => ({fixtureMode:true,writeJSON:vi.fn()}))

const person=(id:string,name:string,n:string):Contact=>({
  id, display_name:name, notes:name, favorite:id==='2', preferred_line_id:id,
  phones:[{id,number:n,region:'US',label:'Home',primary:true}]
})

it('finds duplicate names and normalized numbers, preserving both entries in the preview',()=>{
  const a=person('1','  Alex ','+1 212 555 0198')
  const b=person('2','ＡＬＥＸ','+12125550199')
  const c=person('3','Claire','(212) 555-0198')
  expect(duplicateGroups([a,b,c])).toEqual([[a,b],[a,c]])
  expect(contactPrimaryLabel(c.phones)).toContain('+1')
  expect(previewMerge(a,b)).toMatchObject({favorite:true,line:'1',lineConflict:true,invalid:false,notes:'Alex\nＡＬＥＸ'})
  expect(previewMerge(a,a).invalid).toBe(true)
  a.phones[0]!.normalized_number = c.phones[0]!.normalized_number = '+12125550198'
  expect(previewMerge(a,c)).toMatchObject({ duplicatePhone:true, phones:a.phones })
  expect(previewMerge(a,{...b,notes:'X'.repeat(4000)}).invalid).toBe(true)
})

it('exports all pages and refuses a repeating cursor or inconsistent address book',async()=>{
  const a=person('1','Alex','+12125550198'), b=person('2','Bob','+12125550199')
  const page=(row:Contact, next:string)=>({items:[row],meta:{limit:1,has_more:!!next,next_cursor:next}})
  expect(await contactPages(async cursor=>cursor?page(b,''):page(a,'b'))).toEqual([a,b])
  await expect(contactPages(async cursor=>cursor?page(b,'b'):page(a,'b'))).rejects.toThrow()
  await expect(contactPages(async cursor=>cursor?page(a,''):page(a,'b'))).rejects.toThrow()
})

const book={revision:1,contacts:{'+12125550199':'personal'},prefixes:[
  {prefix:'+1',line_id:'base'}, {prefix:'+1212',line_id:'work'}, {prefix:'100',line_id:'short'}
]}

it('matches local and international forms, longest prefixes and manual conflicts',()=>{
  expect(chooseRule(book,'(212) 555-0198','US')).toEqual({id:'work',conflict:false,match:'+1212'})
  expect(chooseRule(book,'10086','CN').id).toBe('short')
  expect(chooseRule(book,'+12125550199','US')).toMatchObject({id:'personal',conflict:true,match:'contact'})
  expect(chooseRule(book,'+12125550199','US','work').conflict).toBe(true)
  expect(chooseRule(book,'*123#','US').id).toBe('')
  expect(chooseRule({...book,contacts:{'+12125550199':''}},'+12125550199','US').conflict).toBe(true)
  expect(validDialPrefix('+0')).toBe(false)
  expect(validDialPrefix('100')).toBe(true)
})

it('requires a new confirmation for a changed number, route, rule revision or read failure; bypasses rules for replies',async()=>{
  const scope=effectScope()
  const target=ref('+12125550199'),selected=ref('personal'),active=ref(true)
  const p=scope.run(()=>useDialRules(target,ref(''),active,selected))!
  ruleBook.value=book
  await nextTick()
  expect(p.blocked.value).toBe(true)
  p.confirm()
  expect(p.blocked.value).toBe(false)
  ruleBook.value={...book,revision:2}
  expect(p.blocked.value).toBe(true)
  p.confirm()
  selected.value='work'
  expect(p.blocked.value).toBe(true)
  target.value='+12125550198'
  expect(p.blocked.value).toBe(false)
  ruleState.value='loading'
  p.confirm()
  expect(p.blocked.value).toBe(true)
  ruleState.value='error'
  expect(p.blocked.value).toBe(true)
  active.value=false
  expect(p.blocked.value).toBe(false)
  scope.stop()
})
