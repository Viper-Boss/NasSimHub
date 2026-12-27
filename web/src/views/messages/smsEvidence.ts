import type { Message } from '../../api/types'

const states = ['sent','failed','queued','retry','sending','unknown','expired','cancelled','dropped'] as const
type Dispatch = { state: typeof states[number]; attempts: number; backup: boolean }
type Evidence = {
  read?: boolean
  shared_read?: boolean
  receipt?: Message['delivery_status']
  trackable?: boolean
  dispatches?: Dispatch[]
}

export function smsEvidenceRows(
  data: unknown, message: Pick<Message,'id'|'direction'>, admin: boolean, zh: boolean
): string[] {
  const e = data as Evidence & { id?: string; direction?: string }
  const invalid = () => { throw new Error('Invalid SMS status') }
  if (!e || e.id !== message.id || e.direction !== message.direction) return invalid()
  if (message.direction === 'outgoing') {
    if (e.receipt === 'delivered') return [zh ? '运营商回执 · 已送达' : 'Carrier report · Delivered']
    if (e.receipt === 'failed') return [zh ? '发送失败' : 'Delivery failed']
    if (e.receipt === 'submitted') return [e.trackable === true
      ? (zh ? '已提交 · 等待送达回执' : 'Submitted · Awaiting delivery report')
      : (zh ? '已提交 · 未确认送达' : 'Submitted · Delivery unconfirmed')]
    return [zh ? '暂无送达回执' : 'No delivery report']
  }
  if (typeof e.read !== 'boolean') return invalid()
  const rows = [e.read ? (zh ? '当前账户 · 已读' : 'Your account · Read')
    : (zh ? '当前账户 · 未读' : 'Your account · Unread')]
  if (!admin) return rows
  if (e.shared_read === true) rows.push(zh ? '已记录共享已读标记' : 'Shared read marker recorded')
  if (e.dispatches === undefined) return [...rows, zh ? 'NAS 转发记录暂不可用' : 'NAS forwarding history unavailable']
  if (!Array.isArray(e.dispatches)) return invalid()
  if (!e.dispatches.length) return [...rows, zh ? 'NAS 近期无匹配转发记录' : 'No matching recent NAS dispatch']
  const labels = zh
    ? ['通道已接受','失败','排队中','等待重试','发送中','结果未确认','已过期','已取消','规则过滤']
    : ['Sent to channel','Failed','Queued','Retry scheduled','Sending','Unconfirmed','Expired','Cancelled','Filtered']
  e.dispatches.forEach((d,i) => {
    const index = states.indexOf(d?.state)
    if (index < 0 || !Number.isSafeInteger(d.attempts) || d.attempts < 0 || typeof d.backup !== 'boolean') return invalid()
    const target = zh ? 'NAS 转发' : 'NAS dispatch'
    const backup = d.backup ? (zh ? ' · 备用通道' : ' · Backup') : ''
    rows.push(target + ' ' + (i+1) + ' · ' + labels[index] + backup + (zh ? ' · 尝试 ' : ' · Attempts ') + d.attempts)
  })
  return rows
}

export function smsEvidenceCopy(zh: boolean) {
  return zh
    ? { unavailable: '状态暂不可用', close: '收起状态', open: '短信状态', refresh: '刷新', pending: '查询中…' }
    : { unavailable: 'Status unavailable', close: 'Hide status', open: 'SMS status', refresh: 'Refresh', pending: 'Checking…' }
}
