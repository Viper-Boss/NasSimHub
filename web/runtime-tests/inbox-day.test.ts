import { expect, it } from 'vitest'
import type { MessageThread } from '../src/api/types'
import { brandFor, brandIndex, threadFacets, collectCodeSuggestions } from '../src/utils/smsInsight'
import { parseThread } from '../src/api/normalize'
import { groupMessages, rowBrand, type LibraryRow } from '../src/utils/smsLibrary'
import { codeExpiry, liveCode, statedLifetime } from '../src/utils/otpLifetime'

function incoming(id: string, peer: string, platform: string, line = 'red'): LibraryRow {
  return { id, peer, line_id: line, details: { topics: [], platform }, direction:'incoming',
    timestamp:'2026-01-01T00:00:00Z', content:'【'+platform+'】通知', junk:false }
}
it('does not treat a sent preview as an incoming credential or brand', () => {
  const row = {key:'red|101',line_id:'red',peer:'101',last_content:'【建行】验证码 246813',
    last_timestamp:'2026-01-01T00:00:00Z',last_message_id:'77',favorite:false,marked_unread:false}
  const outgoing = parseThread({...row,last_type:2})
  expect(collectCodeSuggestions([outgoing],{})).toEqual([])
  expect(threadFacets(outgoing).bySignature.size).toBe(0)
  const incoming = parseThread({...row,last_type:1})
  const brands = brandIndex([{line_id:'red',peer:'101',source:'建行',label:'海岸'}])
  expect(collectCodeSuggestions([incoming],{},'',3,true,brands)[0]?.source).toBe('海岸')
})
it('combines aliases across senders but never changes numbers, originals or outgoing messages', () => {
  const a=incoming('1','102','建行')
  const b=incoming('2','103','中国建设银行','blue')
  const c: LibraryRow={...a, id:'3', direction:'outgoing'}
  const groups=groupMessages([a,b,c],'all',false,brandIndex([]))
  expect(groups.map(g=>g.map(r=>r.peer))).toEqual([['102','103'],['102']])
  expect(groups[0]?.[1]?.content).toBe('【中国建设银行】通知')
  expect(groupMessages([a,b,c],'all',false).length).toBe(3)
})
it('keeps manual corrections limited to one line, service number and signature', () => {
  const b=incoming('1','102','建行')
  const rule={line_id:'red', peer:'102', source:'建行',label:'海岸卡'}
  const rules=brandIndex([rule])
  expect(rowBrand(b,rules)).toEqual({name:'海岸卡',edited:true})
  expect(rowBrand({...b,line_id:'blue'},rules).name).toBe('建设银行')
  expect(rowBrand({...b,peer:'103'},rules).name).toBe('建设银行')
  expect(brandFor(rules,'red','102','中信银行').name).toBe('中信银行')
  expect(rowBrand({...b,direction:'outgoing'},rules).name).toBe('')
  const thread={line_id:'red',peer:'102',last_content:b.content} as MessageThread
  expect(threadFacets(thread,[],rules).bySignature.get('海岸卡')).toEqual(new Set(['bank']))
  const exclude=brandIndex([{...rule,label:''}])
  expect(threadFacets(thread,[],exclude).bySignature.size).toBe(0)
  expect(threadFacets(thread,[],brandIndex([])).bySignature.has('建设银行')).toBe(true)
})
it('does not turn unknown validity or unrelated retry intervals into countdowns', () => {
  const when='2026-01-01T00:00:00Z'
  for (const body of ['登录验证码 000011', '验证码 000011，15 分钟后重试', 'OTP is 000011. Invalid for 20 minutes']) {
    expect(statedLifetime(body)).toBe(0)
    expect(liveCode(codeExpiry(body,when),when,Date.parse(when)+300000)).toBe(false)
  }
  expect(statedLifetime('验证码 000011，有效期：2 分钟')).toBe(120)
  expect(statedLifetime('OTP is 000011, expires in 90 seconds')).toBe(90)
  expect(statedLifetime('验证码 000011，请在 60 秒 内使用')).toBe(60)
  expect(statedLifetime('验证码 000011，10分钟有效，30秒后失效')).toBe(30)
})
