import type { CallRecord, Message, MessageThread, Page } from '../api/types'
import type { ListQuery, MessageQuery } from '../api/gateway'

export interface AssetReading {
  at: string
  minutes?: number
  sms?: number
  bill?: number
  balance?: number
  gb?: number
}
export interface CarrierReading extends AssetReading {
  source: string
}
export interface SimRecord {
  id: string
  phone?: string
  origin?: string
  note?: string
  lastTopUp?: string
  blockRoamingCalls?: boolean
  blockRoamingSMS?: boolean
  preferHomeCarrier?: boolean
  preferredPrefixes?: string
  backupLine?: string
  routeFrom?: number | null
  routeTo?: number | null
  name: string
  carrier: string
  plan: string
  tag: string
  expires: string
  lastUse: string
  threshold: number | null
  idleDays: number | null
  keepDays?: number | null
  renewals?: string[]
  monthlyFee?: number | null
  quietStart?: number | null
  quietEnd?: number | null
  manualCalls?: boolean
  pauseForward?: boolean
  history: AssetReading[]
  station: string
}
export interface Station {
  id: string
  name: string
  place: string
  lat: number | null
  lon: number | null
}
export interface AssetBook {
  cards: SimRecord[]
  stations: Station[]
}

export function emptyRecord(id: string): SimRecord {
  return { id, name: '', carrier: '', plan: '', tag: '', expires: '', lastUse: '', threshold: 10, idleDays: 90, history: [], station: '' }
}
export function emptyStation(id: string): Station {
  return { id, name: '', place: '', lat: null, lon: null }
}

export function validStation(point: Station): boolean {
  if (point.lat === null && point.lon === null) return true
  return typeof point.lat === 'number' && Math.abs(point.lat) <= 90 &&
    typeof point.lon === 'number' && Math.abs(point.lon) <= 180
}

export function validRouting(card:SimRecord):boolean {
  const {routeFrom:a,routeTo:b} = card
  return (card.phone===undefined || typeof card.phone==='string' && (!card.phone || /^\+?[0-9 ()-]{3,26}$/.test(card.phone))) &&
    [card.origin,card.note,card.backupLine].every(v => v===undefined || (typeof v==='string' && v.length<=256)) &&
    [card.blockRoamingCalls,card.blockRoamingSMS,card.preferHomeCarrier].every(v => v===undefined || typeof v==='boolean') &&
    (!card.backupLine || card.id!=='line:'+card.backupLine) &&
    (!card.lastTopUp || /^\d{4}-\d{2}-\d{2}$/.test(card.lastTopUp) && Number.isFinite(Date.parse(card.lastTopUp))) &&
    (card.preferredPrefixes===undefined || typeof card.preferredPrefixes==='string' && (!card.preferredPrefixes ||
      card.preferredPrefixes.length<=180 && card.preferredPrefixes.split(/[,，]/).every(p=>/^\+?\d{1,15}$/.test(p.trim())))) &&
    ((a==null && b==null) || (a!=null && b!=null && a!==b && [a,b].every(v=>Number.isInteger(v)&&v>=0&&v<=23)))
}

// A node intentionally omits the ICCID. Never join SIMs by a phone number,
// share history automatically or silently overwrite a destination profile.
export function moveProfile(book:AssetBook, profile:SimRecord, to:string, active:Set<string>, confirmed:boolean):AssetBook|null {
  if(!confirmed||!to.startsWith('line:')||profile.id===to||active.has(profile.id)||!active.has(to)||
    book.cards.some(c=>c.id===to)||!book.cards.some(c=>c.id===profile.id)) return null
  const cards=book.cards.map(c=>{
    const moved=c.id===profile.id?{...profile,id:to,station:''}:c
    const backup=moved.backupLine && 'line:'+moved.backupLine===profile.id ? to.slice(5):moved.backupLine
    return {...moved,backupLine:backup && 'line:'+backup===moved.id?'':backup}
  })
  const next={...book,cards}
  return validBook(next)?next:null
}

export function validBook(value: AssetBook): boolean {
  return Array.isArray(value?.cards) && Array.isArray(value.stations) &&
    value.cards.every(card => card && typeof card.id === 'string' && card.id &&
      [card.name, card.carrier, card.tag, card.plan, card.expires, card.lastUse, card.station].every(v => typeof v === 'string') &&
      (card.threshold === null || Number.isFinite(card.threshold)) &&
      validRouting(card) && validRenewals(card) &&
      (card.idleDays === null || Number.isInteger(card.idleDays)) &&
      (card.monthlyFee==null || (Number.isFinite(card.monthlyFee) && card.monthlyFee>=0)) &&
      ((card.quietStart==null && card.quietEnd==null) || (card.quietStart!=null && card.quietEnd!=null &&
        [card.quietStart,card.quietEnd].every(v=>Number.isInteger(v)&&v>=0&&v<=23) && card.quietStart!==card.quietEnd)) &&
      Array.isArray(card.history) && card.history.every(item => item &&
        Number.isFinite(Date.parse(item.at)) && (item.balance === undefined || Number.isFinite(item.balance)) &&
        (item.gb === undefined || Number.isFinite(item.gb) && item.gb>=0) &&
        [item.minutes,item.bill,item.sms].every(v=>v===undefined||Number.isFinite(v)&&v>=0))) &&
    value.stations.every(s => s && typeof s.id === 'string' && s.id && typeof s.name === 'string' &&
      typeof s.place === 'string' && validStation(s)) &&
    new Set(value.cards.map(card => card.id)).size === value.cards.length &&
    new Set(value.stations.map(s => s.id)).size === value.stations.length
}

export function carrierNumber(value: string): string {
  const number = value.replace(/[\s()-]/g, '').replace(/^(?:\+86|0086|86)(?=100)/, '')
  return /^(?:10086|1008611|10010|10011|10000|10001|10099)$/.test(number) ? number : ''
}

// A recognized sender number is a hint, not a proof of origin. Never infer
// money from a recharge amount or data remaining from the total or usage.
export function parseCarrierText(input: string): Omit<AssetReading,'at'> | null {
  const text = input.slice(0, 8192).normalize('NFKC').replace(/\s+/g, '')
  if (/验证码|校验码|动态码|动态密码|一次性密码|银行|回复TD|退订|限时优惠|OTP/i.test(text)) return null
  const result: Omit<AssetReading,'at'> = {}
  const minutes=/(?:剩余(?:国内|全国|套餐内|通用){0,2}(?:语音|通话)(?:时长|分钟数)?|(?:语音|通话)(?:时长|分钟数)?(?:还)?剩余)(?:为|约为)?[:]*(\d{1,6})分钟(?!以下|以上|以内)/.exec(text)
  const sms=/(?:剩余(?:国内|套餐内)?短信|短信(?:还)?剩余)(?:为)?[:]*(\d{1,7})条(?!以下|以上|以内)/.exec(text)
  const bill=/(?:本月已消费|本月累计消费|本月已产生话费|当月已消费|本月消费金额)(?:为)?[:¥￥]*(\d{1,6}(?:\.\d{1,2})?)元/.exec(text)
  if(minutes)result.minutes=Number(minutes[1])
  if(sms)result.sms=Number(sms[1])
  if(bill)result.bill=Number(bill[1])
  const amount = /(?:话费余额|账户余额|帐户余额|可用余额|实时余额|可用话费|剩余话费|话费剩余|余额)(?:为|是|还有|仅剩|约为)?[:¥￥]*(-?\d{1,7}(?:\.\d{1,4})?)(?:元|人民币)/.exec(text)
  const debt = /(?:欠费金额|当前欠费|已欠费|欠费)(?:为|是)?[:¥￥]*(\d{1,7}(?:\.\d{1,4})?)元/.exec(text)
  if (amount) result.balance = Number(amount[1])
  else if (debt) result.balance = -Number(debt[1])
  // Prefer generic data over a domestic directional offer. Ambiguous
  // thresholds and purchase offers are intentionally left unparsed.
  const usage = text.replace(/(?:定向|夜间|专属|闲时|赠送)[^。;，,]{0,60}/g, '')
  const match = /(?:剩余(?:国内|全国|套餐内|通用|高速|可用){0,3}流量|流量(?:还|已)?(?:剩余|余量|可用|剩|还剩)|流量[^。;，,]{0,20}?[，,](?:还剩|剩余)|可用流量)(?:为|是|还有|约为)?[:]*(\d{1,8}(?:\.\d{1,6})?)([KMGT])B?(?![a-z/])/i.exec(usage)
  if (match && !/^(?:以内|以下|以上|时)/.test(usage.slice(match.index + match[0].length))) {
    const scale: Record<string, number> = { K: 1 / 1048576, M: 1 / 1024, G: 1, T: 1024 }
    result.gb = Number(match[1]) * scale[match[2]!.toUpperCase()]!
  }
  return Object.keys(result).length ? result : null
}

export function readingFor(message: Message, lineID: string, sender: string): CarrierReading | null {
  const source = carrierNumber(sender)
  if (!source || message.direction !== 'incoming' || message.line_id !== lineID ||
    carrierNumber(message.peer) !== source || !Number.isFinite(Date.parse(message.timestamp))) return null
  const fields = parseCarrierText(message.content)
  return fields ? { source, at: message.timestamp, ...fields } : null
}

// Use one formatter for the whole scan, including dates near the DST boundary.
export function assetCalendar(zone: string) {
  if (!zone) throw new Error('Missing gateway time zone')
  return new Intl.DateTimeFormat('en-US', { timeZone: zone, year: 'numeric', month: '2-digit', day: '2-digit' })
}

export function localDay(date = new Date(), calendar?: Intl.DateTimeFormat): string {
  if (calendar) {
    const parts = Object.fromEntries(calendar.formatToParts(date).map(p => [p.type, p.value]))
    return [parts.year, parts.month, parts.day].join('-')
  }
  return [String(date.getFullYear()), String(date.getMonth() + 1).padStart(2, '0'), String(date.getDate()).padStart(2, '0')].join('-')
}
export function dayDelta(after: string, before: string): number {
  return (Date.parse(after + 'T00:00:00Z') - Date.parse(before + 'T00:00:00Z')) / 86400000
}
export type AssetWarning = 'low' | 'due' | 'expired' | 'idle' | 'keepSoon' | 'keepLate'
// The NAS identifies an asset by its position in privacy-safe notices.
export function saveCard(cards: SimRecord[], record: SimRecord) {
  const index = cards.findIndex(card => card.id === record.id)
  const next = cards.slice()
  if (index < 0) next.push(record)
  else next[index] = record
  return next
}

export function validRenewals(card: SimRecord) {
  const days = card.renewals ?? []
  return Array.isArray(days) && days.length <= 24 &&
    days.every((day,i) => typeof day === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(day) &&
      Number.isFinite(Date.parse(day)) && new Date(day).toISOString().slice(0,10) === day &&
      (!i || day < days[i-1]!)) &&
    (card.keepDays == null || (Number.isInteger(card.keepDays) && card.keepDays >= 1 && card.keepDays <= 3650 && !!days.length))
}
export function keepUntil(card: SimRecord) {
  if (!card.keepDays || !card.renewals?.[0] || !validRenewals(card)) return ''
  return new Date(Date.parse(card.renewals[0]) + 86400000 * card.keepDays).toISOString().slice(0,10)
}
export function renew(card: SimRecord, day: string) {
  if (!day || (card.renewals?.[0] ?? '') >= day) return
  card.renewals = [day, ...(card.renewals ?? [])].slice(0,24)
}
export function warnings(card: SimRecord, amount: number | undefined, lastDay: string, today: string): AssetWarning[] {
  const result: AssetWarning[] = []
  if (amount !== undefined && card.threshold !== null && amount <= card.threshold) result.push('low')
  const deadline = keepUntil(card)
  if (deadline && dayDelta(deadline, today) <= 7) result.push(deadline <= today ? 'keepLate' : 'keepSoon')
  if (card.expires) {
    const remaining = dayDelta(card.expires, today)
    if (remaining < 0) result.push('expired')
    else if (remaining <= 7) result.push('due')
  }
  if (card.idleDays && lastDay && dayDelta(today, lastDay) >= card.idleDays) result.push('idle')
  return result
}
export function sortedReadings(card: SimRecord, sms: CarrierReading[]): CarrierReading[] {
  return [...card.history.map(item => ({ ...item, source: 'manual' })), ...sms]
    .sort((a, b) => Date.parse(b.at) - Date.parse(a.at))
}

export interface AssetScan {
  history: Map<string, CarrierReading[]>
  lastDay: Map<string, string>
  activity?: Map<string, { call?:string; sms?:string; topup?:string }>
  partial: boolean
}

interface Source {
  listThreads: (q: ListQuery) => Promise<Page<MessageThread>>
  listCalls: (filter: 'all', q: ListQuery) => Promise<Page<CallRecord>>
  listMessages: (q: MessageQuery) => Promise<Page<Message>>
}

// Scan summaries, then read just the carrier threads. Enforce an upper bound
// on reads even on a gateway with many years of history. Do not mark as read.
export async function scanAssets(source: Source, cancelled: () => boolean, calendar?: Intl.DateTimeFormat): Promise<AssetScan> {
  const history = new Map<string, CarrierReading[]>()
  const lastDay = new Map<string, string>()
  const activity = new Map<string,{ call?:string; sms?:string; topup?:string }>()
  const targets = new Map<string, MessageThread>()
  const seen = new Set<string>()
  let partial = false
  function record(id: string, raw: string, kind: "call"|"sms"|"topup") {
    if (!Number.isFinite(Date.parse(raw))) { partial = true; return }
    const day = localDay(new Date(raw), calendar)
    if(Date.parse(raw)>Date.now()+60000){partial=true;return}
    const recent=activity.get(id)??{}
    if(day>(recent[kind]??'')) recent[kind]=day
    activity.set(id,recent)
    if(kind==='topup')return
    if (day > (lastDay.get(id) || '')) lastDay.set(id, day)
  }
  async function pages<T>(fetch: (q: ListQuery) => Promise<Page<T>>, consume: (item: T) => void, cap: number) {
    const cursors = new Set<string>()
    let cursor: string | undefined
    try {
      for (let page = 0; page < cap; page++) {
        if (cancelled()) return
        const res = await fetch({ limit: 100, cursor })
        if (cancelled()) return
        res.items.forEach(consume)
        if (!res.meta?.has_more) return
        cursor = res.meta.next_cursor
        if (!cursor || cursors.has(cursor)) break
        cursors.add(cursor)
      }
    } catch { /* Render confirmed readings only, with a partial-data notice. */ }
    partial = true
  }
  await Promise.all([
    pages(q => source.listThreads(q), thread => {
      record(thread.line_id, thread.last_timestamp,'sms')
      if (carrierNumber(thread.peer)) targets.set(thread.key, thread)
    }, 5),
    pages(q => source.listCalls('all', q), call => {
      if (!call.missed && call.duration_seconds > 0) record(call.line_id, call.started_at,'call')
    }, 5)
  ])
  let count = 0
  for (const target of targets.values()) {
    if (cancelled()) break
    if (++count > 24) { partial = true; break }
    await pages(q => source.listMessages({ ...q, line_id: target.line_id, peer: target.peer }), message => {
      if (message.line_id===target.line_id && message.direction==='incoming' && carrierNumber(message.peer)===carrierNumber(target.peer) &&
        /(?:充值成功|缴费成功|已成功充值|已成功缴费|话费已到账)/.test(message.content) &&
        !/验证码|退订|将于|如未|若未|如已|失败|http|优惠|赠送/.test(message.content))record(message.line_id,message.timestamp,'topup')
      const parsed = readingFor(message, target.line_id, target.peer)
      const key = target.line_id + '/' + message.id
      if (!parsed || seen.has(key)) return
      seen.add(key)
      if (!history.has(target.line_id)) history.set(target.line_id, [])
      history.get(target.line_id)!.push(parsed)
    }, 2)
  }
  return { history, lastDay, partial, activity }
}
