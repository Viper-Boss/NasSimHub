import { expect,it } from 'vitest'
import type {Message, MessageThread} from '../src/api/types'
import { threadTopics, smsSignature, threadFacets, signatureGroups } from '../src/utils/smsInsight'
it('keeps bills and OTPs discoverable under the bank and rejects outgoing or unrelated messages',()=>{
  const t={line_id:'a',peer:'x',last_content:'【建行信用卡】账单应还金额',last_message_id:'last'} as MessageThread
  const row={id:'1',line_id:'a',peer:'x',direction:'incoming',content:'【建行】验证码 123456'} as Message
  expect([...threadTopics(t,[row,{...row,line_id:'b',content:'包裹'}])].sort()).toEqual(['bank','bill','code'])
  expect(smsSignature(t.last_content!)).toBe('建设银行')
  expect(threadTopics(t,[{...row,id:'last',direction:'outgoing'}]).size).toBe(0)
  expect(smsSignature('【constructor】')).toBe('constructor')
  expect([...threadTopics({...t,last_content:'【银行】账单优惠券退订'})]).toEqual(['promo'])
})


it('matches topic and signature on the same incoming SMS and keeps original numbers on each SIM', () => {
  const first = { key: 'first', line_id: 'a', peer: '1060001', last_content: '【建行】通知', last_message_id: 'last' } as MessageThread
  const next = { ...first, key: 'next', line_id: 'b', peer: '1060002', last_content: '【中国建设银行】账户通知' }
  const row = { id: '1', line_id: 'a', peer: first.peer, direction: 'incoming', content: '【快递】验证码 123456' } as Message
  const one = threadFacets(first, [
    row, { ...row, id: '2', content: '【建行】账单' },
    { ...row, id: '3', content: '【建行】验证码 678910', line_id: 'b' },
    { ...row, id: '4', content: '【建行】验证码 678910', peer: next.peer },
    { ...row, id: '5', content: '【中信银行】通知', direction: 'outgoing' }
  ])
  expect(one.bySignature.get('建设银行')).toEqual(new Set(['bank', 'bill']))
  expect(one.bySignature.get('快递')).toEqual(new Set(['code']))
  expect(one.bySignature.has('中信银行')).toBe(false)
  expect(threadTopics(first)).toEqual(new Set(['bank']))
  const index = new Map([[first.key, one], [next.key, threadFacets(next)]])
  const groups = signatureGroups([first, next], index)
  expect(groups.find(group => group.source === '建设银行')?.keys).toEqual(['first', 'next'])
  expect(signatureGroups([first, next], new Map([[next.key, threadFacets(next)]]))).toEqual([
    { source: '建设银行', keys: ['next'], unread: 0 }
  ])
  expect([first.peer, next.peer]).toEqual(['1060001', '1060002'])
})
