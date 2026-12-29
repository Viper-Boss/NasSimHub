import type { SmsCategory } from '../../utils/smsInsight'

// Quote amounts and deadlines exactly. No inference from balances, transaction
// times, partial payments or the date the SMS was received.
const amountPattern = /(?:[账帐]单金额|[账帐]单总额|应还款?金额|应还款?总额|应还款?|需还款?|amount due|balance due)[为是：:\s]{0,6}((?:(?:人民币|CNY|RMB|USD|[￥¥$])\s*)?(?:\d{1,3}(?:,\d{3})+|\d{1,12})(?:\.\d{1,2})?(?!\d|[.,]\d|\s*[年月日折%万亿])(?:\s*(?:元|美元))?)/gi
const datePattern = /(?:还款日(?:期)?|还款截止日(?:期)?|还款期限|还款截止|还款到期日|due date|payment due|pay by|请于)[为是：:\s至]{0,6}((?:\d{4}[年./-])?\d{1,2}[月./-]\d{1,2}[日号]?)(?!\d|[./-]\d)/gi

function uniqueMatch(values: string[]) {
  return new Set(values).size === 1 ? values[0] : undefined
}

function billDetails(text: string) {
  const amounts = [...text.matchAll(amountPattern)]
    .filter(match => !/(?:最低(?:还款)?|minimum)\s*$/i.test(text.slice(Math.max(0, match.index! - 12), match.index)))
    .map(match => match[1]!.trim())
  const dates = [...text.matchAll(datePattern)].filter(match => {
    if (match[0].startsWith('请于') && !/^(?:之?前)?(?:完成|及时|足额|全额)?(?:还款|偿还|还清)/.test(text.slice(match.index! + match[0].length))) return false
    const parts = match[1]!.match(/\d+/g)!.map(Number)
    const day = parts.pop()!
    const month = parts.pop()!
    const year = parts.pop() ?? 2000
    return month >= 1 && month <= 12 && day > 0 && day <= new Date(Date.UTC(year, month, 0)).getUTCDate()
  }).map(match => match[1]!)
  return { amount: uniqueMatch(amounts), due: uniqueMatch(dates) }
}

export function smsSummary(content: string, category: SmsCategory) {
  const text = content.trim().slice(0, 12000)
  if (category === 'code' || !text) return
  const bill = category === 'bill'
  if (!bill && text.length < 70) return

  // Extract up to two original sentences, favoring deadlines and actions.
  const sentences = [...new Set(text.split(/(?<=[。！？；!?;\n])|(?<=\.)\s+/)
    .map(sentence => sentence.trim()).filter(Boolean))]
  const salient = sentences.filter(sentence => /截止|请于|到期|应还|还款|缴费|取件|办理|变更|取消|暂停|恢复|生效|重要|提醒|通知|deadline|due|please|before/i.test(sentence))
  const excerpts = [...new Set([...salient, ...sentences])].slice(0, 2)
    .map(sentence => sentence.length > 90 ? Array.from(sentence).slice(0, 90).join('') + '…' : sentence)
  return { bill, ...(bill ? billDetails(text) : {}), excerpts: text.length < 70 ? [] : excerpts }
}
