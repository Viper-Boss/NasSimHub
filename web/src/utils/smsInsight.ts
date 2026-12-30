import type { Message, MessageThread } from '../api/types'

export type SmsCategory = 'code' | 'bank' | 'bill' | 'courier' | 'carrier' | 'promo' | 'travel' | 'purchase' | 'security' | 'normal' | 'scam'
export type SmsInsight = { category: SmsCategory; source: string; code: string }

// Adapted from the user's HomeSIM smsMeta.js. Heuristics describe message text,
// not verified sender identity. Requiring digits avoids treating "code below"
// or "OTP expires" as credentials. Lookarounds prevent truncating longer IDs.
const token = '([A-Z0-9]{4,8})(?![A-Z0-9])'
const codePatterns = [
  new RegExp('(?:验证码|校验码|动态密码|动态码|交易码|授权码)[：:\\s，,是为]{0,8}' + token, 'i'),
  new RegExp('\\b(?:verification\\s+code|security\\s+code|one[- ]time\\s+(?:code|password)|OTP|code)(?:\\s+is)?[：:\\s-]{1,8}' + token, 'i'),
  /(?<![A-Z0-9])([A-Z0-9]{4,8})(?![A-Z0-9])\s*(?:是您的|为您的|is your)\s*(?:验证码|校验码|verification code|security code|OTP)/i
]

export function analyzeSms(value: string): SmsInsight {
  const text = String(value || '').slice(0, 12000)
  const source = /【([^】\r\n]{1,24})】/.exec(text)?.[1] || ''
  for (const pattern of codePatterns) {
    const code = pattern.exec(text)?.[1] || ''
    if (/\d/.test(code)) return { category: 'code', source, code }
  }
  let category: SmsCategory = 'normal'
  // An opt-out/advertising message is promotional even if it mentions a bank.
  if (/退订|回复\s*TD|优惠券|限时|unsubscribe/i.test(text)) category = 'promo'
  else if (/取件码|快递|快件|驿站|包裹|配送|揽收|顺丰|中通|圆通|菜鸟/.test(text)) category = 'courier'
  else if (/(?:账单|帐单|应还(?:款|金额)|还款日|缴费通知|电费通知|水费通知|月结单|statement due|bill due)/i.test(text)) category = 'bill'
  else if (/异地登录|登录提醒|安全提醒|风险提示|异常登录|密码修改|修改密码|安全验证|重置密码|security alert|login alert/i.test(text)) category = 'security'
  else if (/航班|航空|登机|车次|检票|火车票|铁路|高铁|12306|出行|flight\s*[a-z0-9]{2}\d/i.test(text)) category = 'travel'
  else if (/消费|支付|付款|支出|扣款|交易|退款|商户|订单|purchase|payment/i.test(text)) category = 'purchase'
  else if (/银行|储蓄卡|借记卡|信用卡|账户余额|银行卡/.test(text)) category = 'bank'
  else if (/中国移动|中国联通|中国电信|话费|套餐|流量/.test(text)) category = 'carrier'
  return { category, source, code: '' }
}

// A conversation may contain several kinds of incoming SMS. A preview is
// used only before that exact message has been loaded with its direction.
export type BrandRule = { line_id: string; peer: string; source: string; label: string }
export type BrandIndex = ReadonlyMap<string, string>

function brandKey(line: string, peer: string, source: string) {
  return JSON.stringify([line, peer, source.trim()])
}
export function brandIndex(rules: BrandRule[]): BrandIndex {
  return new Map(rules.map(r => [brandKey(r.line_id, r.peer, r.source), r.label]))
}
export function brandFor(index: BrandIndex | undefined, line: string, peer: string, source: string) {
  const value = index?.get(brandKey(line, peer, source))
  return { name: value ?? canonicalSignature(source.trim()), edited: value !== undefined }
}
export type SmsTopicOverride = (id: string, text: string) => SmsCategory | undefined
export function threadFacets(thread: MessageThread, messages: readonly Message[] = [], brands?: BrandIndex, override?: SmsTopicOverride) {
  const topics = new Set<SmsCategory>()
  // A service number may carry messages from different companies. Keep
  // categories for each signature separate, even within the same thread.
  const bySignature = new Map<string, Set<SmsCategory>>()
  let loaded = false
  const include = (id: string, text: string) => {
    const row = analyzeSms(text)
    const source = brandFor(brands, thread.line_id, thread.peer, row.source).name
    const group = source ? bySignature.get(source) ?? new Set<SmsCategory>() : undefined
    if (group) bySignature.set(source, group)
    const add = (category: SmsCategory) => {
      topics.add(category)
      group?.add(category)
    }
    const corrected = override?.(id, text)
    if (corrected) return add(corrected)
    const bank = /银行/.test(canonicalSignature(row.source.trim())) && row.category !== 'promo'
    if (bank) add('bank')
    if (row.category!=='promo'){
      if (/消费|支付|付款|支出|扣款|交易|退款|商户|订单|purchase|payment/i.test(text)) add('purchase')
      if (/异常登录|安全提醒|风险提示|安全验证|修改密码|异地登录|密码修改|重置密码|security alert/i.test(text)) add('security')
      if (/航班|检票|车次|铁路|高铁|12306|火车票|登机/.test(text)) add('travel')
    }
    if (!bank || row.category !== 'normal') add(row.category)
  }
  for (const m of messages) {
    if (m.line_id !== thread.line_id || m.peer !== thread.peer) continue
    if (m.id === thread.last_message_id) loaded = true
    if (m.direction === 'incoming') include(m.id, m.content)
  }
  if (!loaded && thread.last_type !== 2 && thread.last_content) include(thread.last_message_id, thread.last_content)
  return { topics, bySignature }
}

export function threadTopics(thread: MessageThread, messages: readonly Message[] = []) {
  return threadFacets(thread, messages).topics
}

export type CodeSuggestion = {
  key: string; threadKey: string; code: string; source: string; timestamp: string; previewOnly: boolean; content: string; peer: string
}

export function collectCodeSuggestions(
  threads: readonly MessageThread[],
  loaded: Record<string, { data: Message[] }>,
  lineFilter = '',
  maximum = 50,
  includePreviews = true,
  brands?: BrandIndex
): CodeSuggestion[] {
  const result: CodeSuggestion[] = []
  const seen = new Set<string>()
  for (const thread of threads) {
    if (lineFilter && lineFilter !== 'all' && thread.line_id !== lineFilter) continue
    const messages = loaded[thread.key]?.data || []
    const add = (id: string, content: string, timestamp: string, previewOnly: boolean) => {
      const insight = analyzeSms(content)
      if (!insight.code || !Number.isFinite(Date.parse(timestamp))) return
      const key = JSON.stringify([thread.key, id])
      if (seen.has(key)) return
      seen.add(key)
      const source = brandFor(brands, thread.line_id, thread.peer, insight.source).name
      result.push({ key, threadKey: thread.key, code: insight.code, source: source || thread.contact_name || thread.peer, timestamp, previewOnly, content, peer: thread.peer })
    }
    for (const message of messages) {
      if (message.direction === 'incoming') add(message.id, message.content, message.timestamp, false)
    }
    // Older servers can omit direction. Label these as previews, and never
    // advertise a known outgoing SMS as a code from a third party.
    if (includePreviews && thread.last_type !== 2 && !messages.some(message => message.id === thread.last_message_id)) {
      add(thread.last_message_id, thread.last_content || '', thread.last_timestamp, true)
    }
  }
  return result.sort((a, b) => Date.parse(b.timestamp) - Date.parse(a.timestamp)).slice(0, maximum)
}

const signatureAliases: Record<string, string> = {
  '中国建设银行': '建设银行', '建行': '建设银行', '建设银行': '建设银行',
  '中信银行信用卡': '中信银行', '中信银行': '中信银行',
  '中国工商银行': '工商银行', '工商银行': '工商银行', '工行': '工商银行',
  '中国农业银行': '农业银行', '农业银行': '农业银行', '农行': '农业银行',
  '中国银行信用卡': '中国银行', '中行': '中国银行', '交通银行信用卡': '交通银行',
  '建行信用卡': '建设银行', '中国建设银行信用卡': '建设银行', '工行信用卡': '工商银行',
  '招行': '招商银行', '中信信用卡': '中信银行', '中国邮政储蓄银行': '邮储银行',
  '招商银行信用卡': '招商银行', '招商银行': '招商银行'
}

function canonicalSignature(source: string) {
  return Object.hasOwn(signatureAliases, source) ? signatureAliases[source]! : source
}

export function smsSignature(content: string): string {
  return canonicalSignature(analyzeSms(content).source.trim())
}

// A reversible view filter, not a contact merge or authenticated identity.
export function signatureGroups(
  threads: readonly MessageThread[],
  index?: ReadonlyMap<string, ReturnType<typeof threadFacets>>
) {
  const groups = new Map<string, { source: string; keys: string[]; unread: number }>()
  for (const thread of threads) {
    const facets = index ? index.get(thread.key) : threadFacets(thread)
    if (!facets) continue
    for (const source of facets.bySignature.keys()) {
      const group = groups.get(source) || { source, keys: [], unread: 0 }
      group.keys.push(thread.key)
      group.unread += thread.unread_count || (thread.marked_unread ? 1 : 0)
      groups.set(source, group)
    }
  }
  return [...groups.values()]
}
