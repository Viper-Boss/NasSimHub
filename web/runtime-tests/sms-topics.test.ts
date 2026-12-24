import { expect,it } from 'vitest'
import type {Message, MessageThread} from '../src/api/types'
import {threadTopics,smsSignature} from '../src/utils/smsInsight'
it('keeps bills and OTPs discoverable under the bank and rejects outgoing or unrelated messages',()=>{
  const t={line_id:'a',peer:'x',last_content:'【建行信用卡】账单应还金额',last_message_id:'last'} as MessageThread
  const row={id:'1',line_id:'a',peer:'x',direction:'incoming',content:'【建行】验证码 123456'} as Message
  expect([...threadTopics(t,[row,{...row,line_id:'b',content:'包裹'}])].sort()).toEqual(['bank','bill','code'])
  expect(smsSignature(t.last_content!)).toBe('建设银行')
  expect(threadTopics(t,[{...row,id:'last',direction:'outgoing'}]).size).toBe(0)
  expect(smsSignature('【constructor】')).toBe('constructor')
  expect([...threadTopics({...t,last_content:'【银行】账单优惠券退订'})]).toEqual(['promo'])
})
