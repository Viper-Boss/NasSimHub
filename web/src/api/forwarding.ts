import { API_ROOT, fixtureMode, get, writeJSON } from './client'
import type { ForwarderChannel } from './client'

export type Category = 'otp' | 'urgent' | 'service' | 'promo' | 'normal'
export type RuleAction = 'full' | 'masked' | 'notice' | 'drop'
export type Rule = {
  name: string
  enabled: boolean
  line_id: string
  sender: string
  keyword: string
  category: Category | ''
  action: RuleAction
  target: string
  backup: string
  priority: boolean
}
export type Policy = { revision: number; unmatched: 'all' | 'drop'; ttl_minutes: number; rules: Rule[] }
export type Sample = { line_id: string; sender: string; content: string }
export type RuleCheck={rule:number;decision:'match'|'shadowed'|'disabled'|'sender'|'line'|'category'|'keyword';repeated?:boolean}
export type Plan = {
  checks?:RuleCheck[]
  ownership?:'nas'|'node_gated'|'unknown'|'unspecified'
  paused?:boolean
  repeated?:boolean
  rule: number
  category: Category
  action: RuleAction | 'unavailable'
  targets: string[]
  backup: string
  priority: boolean
  ttl_minutes: number
}
export type Delivery = {
  id: string
  created: number
  expires: number
  next: number
  category: Category
  action: Plan['action']
  target: string
  priority: boolean
  backup_used: boolean
  failed_primary?: string
  state: 'queued' | 'retry' | 'sent' | 'sending' | 'expired' | 'failed' | 'unknown' | 'dropped' | 'cancelled'
  reason: string
  attempts: number
  can_retry: boolean
}
export type History = { running: boolean; durable: boolean; overflows: number; rows: Delivery[] }

const root = API_ROOT + '/settings/homesim/forwarders/'
const categories = ['otp', 'urgent', 'service', 'promo', 'normal']
const actions = ['full', 'masked', 'notice', 'drop']
const invalid = () => new Error('Invalid forwarding response')

function policy(value: unknown): Policy {
  const p = value as Policy
  if (!Number.isSafeInteger(p?.revision) || p.revision < 1 || !Array.isArray(p.rules) || p.rules.length > 32 ||
      !Number.isInteger(p.ttl_minutes) || p.ttl_minutes < 5 || p.ttl_minutes > 1440 || !['all', 'drop'].includes(p.unmatched) ||
      p.rules.some(r => !r || !actions.includes(r.action) || !(r.category === '' || categories.includes(r.category)) ||
        typeof r.enabled !== 'boolean' || typeof r.priority !== 'boolean' ||
        [r.name, r.sender, r.line_id, r.keyword, r.target, r.backup].some(item => typeof item !== 'string'))) throw invalid()
  return p
}

export async function readPolicy(): Promise<Policy> {
  if (fixtureMode) return { revision: 1, unmatched: 'all', ttl_minutes: 120, rules: [] }
  return policy(await get(root + 'policy'))
}

export async function writePolicy(input: Policy) {
  if (fixtureMode) throw invalid()
  const saved = policy(await writeJSON(root + 'policy', 'PUT', input, 200))
  if (saved.revision !== input.revision + 1) throw invalid()
  return saved
}

// Only the disconnected preview uses this mirror of internal/smsclass.
// Connected clients always run their draft on the gateway via a dry run.
function previewCategory(content: string): Category {
  if (/(验证码|校验码|动态密码|动态码|授权码|交易码|口令|identification code)/i.test(content) && /\d{4,8}/.test(content)) return 'otp'
  if (/欠费|停机|即将用尽|即将耗尽|余额不足|异常|风险|冻结|挂失|封禁|违规|警方|诈骗/.test(content)) return 'urgent'
  if (/流量|套餐|余额|账单|缴费|话费|积分|到期|续费|订单|快递|取件|物流|签收/.test(content)) return 'service'
  return /贷款|借款|额度提升|房产|保险|教育|升学|优惠券|限时|秒杀|折扣|返现|抽奖|退订回|营销|推广/.test(content) ? 'promo' : 'normal'
}

export function previewPlan(input: Policy, sample: Sample, channels: ForwarderChannel[]): Plan {
  const category = previewCategory(sample.content)
  let index=-1
  const checks:RuleCheck[]=input.rules.map((rule,i)=>{
    const decision=!rule.enabled?'disabled':
      rule.line_id&&sample.line_id!==rule.line_id?'line':
      rule.sender&&sample.sender.trim().toLowerCase()!==rule.sender.trim().toLowerCase()?'sender':
      rule.category&&rule.category!==category?'category':
      !sample.content.toLowerCase().includes(rule.keyword.trim().toLowerCase())?'keyword':
      index===-1?'match':'shadowed'
    if(decision==='match')index=i
    return {rule:i+1,decision,repeated:decision==='shadowed'&&!!rule.target&&rule.target===input.rules[index]?.target}
  })
  const r = input.rules[index]
  const active = channels.filter(ch => ch.enabled && ch.events.includes('sms')).map(ch => ch.id)
  const action = r?.action ?? (input.unmatched === 'all' ? 'full' : 'drop')
  const target = r && (active.includes(r.target) ? r.target : active.includes(r.backup) ? r.backup : '')
  return {
    rule: index + 1, category,checks,ownership:sample.line_id?'unknown':'unspecified',
    action: action === 'drop' || !r || target ? action : 'unavailable',
    targets: action === 'drop' ? [] : target ? [target] : r ? [] : active,
    backup: r && r.action !== 'drop' && target === r.target && active.includes(r.backup) ? r.backup : '',
    priority: action !== 'drop' && !!r?.priority,
    ttl_minutes: category === 'otp' ? 5 : input.ttl_minutes
  }
}

export async function simulate(input: Policy, sample: Sample, channels: ForwarderChannel[]) {
  if (fixtureMode) return previewPlan(input, sample, channels)
  const output = await writeJSON(root + 'simulate', 'POST', { policy: input, ...sample }, 200) as Plan
  if (!Number.isInteger(output?.rule) || !Array.isArray(output.targets) || !categories.includes(output.category) ||
      ![...actions, 'unavailable'].includes(output.action)) throw invalid()
  if(output.checks&&(!Array.isArray(output.checks)||output.checks.length!==input.rules.length||
    output.checks.some((c,i)=>!c||c.rule!==i+1||!['match','shadowed','disabled','sender','line','category','keyword'].includes(c.decision))))throw invalid()
  return output
}

export async function history(retry?: Delivery): Promise<History> {
  if (fixtureMode) {
    if (retry) throw invalid()
    return { rows: [], running: false, durable: false, overflows: 0 }
  }
  const output = (retry
    ? await writeJSON(root + 'history', 'POST', { id: retry.id, attempts: retry.attempts }, 200)
    : await get(root + 'history')) as History
  if (!Array.isArray(output?.rows) || output.rows.some(row => !row || typeof row.id !== 'string' ||
      !Number.isInteger(row.attempts) || typeof row.can_retry !== 'boolean')) throw invalid()
  return output
}
