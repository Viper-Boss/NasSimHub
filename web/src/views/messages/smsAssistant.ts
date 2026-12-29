import { computed, reactive, watch } from 'vue'
import { sessionState } from '../../state/session'
import { analyzeSms, type SmsCategory, type SmsTopicOverride } from '../../utils/smsInsight'

export const smsTopics: SmsCategory[] = ['code','bank','bill','courier','purchase','travel','security','carrier','promo']
export function smsTopicLabel(key: SmsCategory, locale: string, t: (key: string) => string) {
  if (key === 'scam') return locale.startsWith('zh') ? '疑似诈骗' : 'Possible scam'
  if (key === 'normal') return locale.startsWith('zh') ? '其他' : 'Other'
  return t('homesim.category.' + key)
}

// Only line IDs, message IDs and corrections live in tab memory. A change
// of identity or permissions revokes all opt-ins, including on other views.
const enabled = reactive(new Map<string, Map<string, SmsCategory>>())
export function revokeSmsAnalysis(keep: readonly string[]) {
  for (const id of enabled.keys()) if (!keep.includes(id)) enabled.delete(id)
}
export const anySmsAssistant = computed(() => enabled.size > 0)
watch(() => JSON.stringify([sessionState.status, sessionState.userID, sessionState.role,
  [...sessionState.allowedLineIDs].sort()]), () => enabled.clear(), { flush: 'sync' })

export function canAssistSms(line: string) {
  return Boolean(line?.trim() && sessionState.status === 'authenticated' && sessionState.userID &&
    (sessionState.role === 'admin' || (sessionState.role === 'member' && sessionState.allowedLineIDs.includes(line))))
}

export function setSmsAssistant(line: string, active: boolean) {
  if (!active) enabled.delete(line)
  else if (canAssistSms(line) && !enabled.has(line)) enabled.set(line, new Map())
}

export function smsCorrections(line: string) {
  return canAssistSms(line) ? enabled.get(line) : undefined
}

export function correctSms(line: string, id: string, value: string) {
  const corrections = smsCorrections(line)
  if (!corrections || !id) return
  if (!value) corrections.delete(id)
  else if ([...smsTopics, 'normal', 'scam'].includes(value)) corrections.set(id, value as SmsCategory)
}

function detectRisk(text: string) {
  return text.slice(0, 12000).split(/[。！？!?\n]/).some(part =>
    !/谨防|反诈|切勿|请勿|不要|诈骗|勿信|不会要求|never share/i.test(part) &&
    /(?:转入|转至|汇至|转账到|打入).{0,8}安全账[户号]|刷单.{0,8}(?:返利|佣金)|(?:解冻|退款|中奖|领取奖金).{0,16}(?:转账|保证金|手续费)|(?:账户异常|账号异常|银行卡冻结|ETC.{0,5}失效).{0,18}(?:点击|访问|https?:\/\/)|(?:请将|请把).{0,8}验证码.{0,10}(?:发给|告知|提供给)|transfer.{0,24}safe account/i.test(part)
  )
}

// Leave the legacy multi-topic filters intact unless a risk or correction applies.
export function smsOverride(line: string): SmsTopicOverride | undefined {
  if (!smsCorrections(line)) return
  return (id, text) => {
    const corrections = smsCorrections(line)
    if (!corrections) return
    const edited = corrections.get(id)
    if (edited) return edited
    if (detectRisk(text)) return 'scam'
    if (/本期应还|还款截止|amount due|payment due/i.test(text) &&
      !['bill', 'code', 'promo'].includes(analyzeSms(text).category)) return 'bill'
  }
}

export function canTranslateSms(line: string, text: string) {
  return canAssistSms(line) && !analyzeSms(text).code &&
    !/验证码|动态码|动态密码|校验码|交易码|授权码|\botp\b|verification code|one[- ]time (?:code|password)|security code/i.test(text)
}
