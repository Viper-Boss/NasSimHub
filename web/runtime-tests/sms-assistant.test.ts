import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { reactive } from 'vue'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import type { Message, MessageThread } from '../src/api/types'
import { sessionState } from '../src/state/session'
import { analyzeSms, threadFacets } from '../src/utils/smsInsight'
import { canTranslateSms, correctSms, setSmsAssistant, smsCorrections, smsOverride } from '../src/views/messages/smsAssistant'
import { smsSummary } from '../src/views/messages/smsSummary'
import SmsAssistant from '../src/views/messages/SmsAssistant.vue'

vi.mock('../src/state/session', () => ({
  sessionState: reactive({ userID: '', status: 'anonymous', role: 'member', allowedLineIDs: [] })
}))
const line = 'sim-a'
const content = '【示例银行】本期账单金额人民币1,234.56元，最低还款额120元，最后还款日为2028年2月29日。'
const message = { id: '1', direction: 'incoming', line_id: line, peer: 'demo', content } as Message
const thread = { last_message_id: '1', line_id: line, peer: 'demo', last_content: content } as MessageThread
const mockSession = (values: object) => Object.assign(sessionState, values)
beforeEach(() => {
  mockSession({ status: 'authenticated', userID: 'a', role: 'member', allowedLineIDs: [line, 'sim-b'] })
  vi.stubGlobal('fetch', vi.fn(() => { throw new Error('Unexpected request') }))
})
afterEach(() => {
  mockSession({ status: 'anonymous' })
  expect(fetch).not.toHaveBeenCalled()
  vi.unstubAllGlobals()
})

it('requires line opt-in and resets edits on user changes, permission changes and explicit removal', () => {
  expect(smsOverride(line)).toBeUndefined()
  setSmsAssistant('denied', true)
  expect(smsCorrections('denied')).toBeUndefined()
  setSmsAssistant(line, true)
  setSmsAssistant('sim-b', true)
  correctSms(line, '1', 'scam')
  expect(smsOverride('sim-b')?.('1', content)).toBeUndefined()
  expect(smsOverride(line)?.('1', content)).toBe('scam')
  setSmsAssistant(line, false)
  setSmsAssistant(line, true)
  expect(smsCorrections(line)?.size).toBe(0)
  mockSession({ userID: 'b' })
  expect(smsCorrections(line)).toBeUndefined()
  setSmsAssistant(line, true)
  mockSession({ allowedLineIDs: ['sim-b'] })
  mockSession({ allowedLineIDs: [line] })
  expect(smsCorrections(line)).toBeUndefined()
})

it('applies a correction to just that message, including its thread preview, and restores automatic facets', () => {
  setSmsAssistant(line, true)
  const override = smsOverride(line)
  correctSms(line, '1', 'courier')
  expect(threadFacets(thread, [], undefined, override).topics).toEqual(new Set(['courier']))
  const facets = threadFacets(thread, [message, { ...message, id: '2', content: '【示例】验证码123456' }], undefined, override)
  expect(facets.bySignature.get('示例银行')).toEqual(new Set(['courier']))
  expect(facets.topics).toEqual(new Set(['code', 'courier']))
  correctSms(line, '1', '')
  expect(threadFacets(thread, [message], undefined, override).topics).toEqual(new Set(['bank', 'bill']))
  expect(threadFacets(thread, [{ ...message, direction: 'outgoing' }], undefined, override).topics.size).toBe(0)
})

it('uses existing categories and flags suspicious requests without treating anti-fraud warnings as requests', () => {
  setSmsAssistant(line, true)
  const classify = (text: string) => smsOverride(line)?.('1', text) ?? analyzeSms(text).category
  expect(['示例银行', '消费20元', '快递已送达', '优惠券退订', '验证码123456', content, '请将余额转入安全账户']
    .map(classify)).toEqual(['bank', 'purchase', 'courier', 'promo', 'code', 'bill', 'scam'])
  expect(classify('反诈提示：请勿转入安全账户')).not.toBe('scam')
  expect(classify('本期应还人民币100元，2027年1月消费记录已生成')).toBe('bill')
  expect(canTranslateSms(line, '验证码：123456')).toBe(false)
  expect(canTranslateSms(line, 'Your OTP is 123-456')).toBe(false)
  expect(canTranslateSms(line, 'Thanks')).toBe(true)
  expect(canTranslateSms('denied', 'Thanks')).toBe(false)
})

it('quotes a labeled amount and date without inferring them from balances, minimum payments or ambiguous dates', () => {
  expect(smsSummary(content, 'bill')).toMatchObject({ amount: '人民币1,234.56元', due: '2028年2月29日' })
  expect(smsSummary('账单应还￥320.10，请于8月3日前还款。', 'bill')).toMatchObject({ amount: '￥320.10', due: '8月3日' })
  expect(smsSummary('账单日7月1日，余额5000元，最低应还100元，最后还款日2月30日', 'bill')).toMatchObject({ amount: undefined, due: undefined })
  expect(smsSummary('账单金额50元，账单金额60元，还款日2月1日，还款日2月2日', 'bill')).toMatchObject({ amount: undefined, due: undefined })
  expect(smsSummary('账单金额10万元。请于10月1日前领奖。', 'bill')).toMatchObject({ amount: undefined, due: undefined })
  expect(smsSummary('账单金额10 万元。优惠到期日7月1日', 'bill')).toMatchObject({ amount: undefined, due: undefined })
  expect(smsSummary('Amount due USD 42.00. Minimum amount due USD 12.00. Due date 2028-02-29.', 'bill')).toMatchObject({ amount: 'USD 42.00', due: '2028-02-29' })
})

it('prioritizes action sentences and skips short messages or verification codes', () => {
  const action = '请于周三前到服务点办理。'
  const text = '欢迎使用。'.repeat(20) + action
  expect(smsSummary(text, 'normal')?.excerpts[0]).toBe(action)
  expect(smsSummary(text, 'code')).toBeUndefined()
  expect(smsSummary('普通短信', 'normal')).toBeUndefined()
})

it('shows consent before processing, supports review of the original and clears on disable', async () => {
  const i18n = createI18n({ legacy: false, locale: 'zh-CN', missingWarn: false, fallbackWarn: false })
  const host = document.createElement('div')
  host.className = 'message-bubble'
  const original = document.createElement('p')
  original.tabIndex = -1
  original.setAttribute('data-sms-original', '')
  host.append(original)
  document.body.append(host)
  const wrapper = mount(SmsAssistant, { attachTo: host, props: { message }, global: { plugins: [i18n] } })
  try {
    await wrapper.get('button').trigger('click')
    expect(wrapper.text()).toContain('不上传')
    expect(wrapper.findComponent({name:'SelectControl'}).exists()).toBe(false)
    await wrapper.get('section button').trigger('click')
    expect(wrapper.text()).toContain('人民币1,234.56元')
    await wrapper.get('section > button').trigger('click')
    expect(document.activeElement).toBe(original)
    wrapper.getComponent({name:'SelectControl'}).vm.$emit('update:modelValue','scam')
    await wrapper.vm.$nextTick()
    expect(wrapper.text()).toContain('已更正')
    await wrapper.get('section > button:last-child').trigger('click')
    expect(wrapper.find('section').exists()).toBe(false)
    expect(smsCorrections(line)).toBeUndefined()
  } finally {
    wrapper.unmount()
    host.remove()
  }
})
