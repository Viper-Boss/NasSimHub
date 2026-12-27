// Closed vocabulary. Do not interpolate backend reason strings, response
// bodies, webhook URLs or phone numbers into the status panel.
type Entry = { at: number; text: string }
type Counts = {
  queued: number
  in_flight: number
  confirmed: number
  failed: number
  unknown: number
  cancelled: number
  last_confirmed?: number
  first_queued?: number
  last_requeued?: number
  channel?: string
  rule?: number
}
type Timeline = {
  received?: string
  observed?: string
  gate?: string
  gate_at?: number
  node?: Counts
  node_at?: number
}
type Attempt = {
  started: number
  finished?: number
  channel: string
  result: string
  reason?: string
  number: number
  next?: number
  backup: boolean
}
type Dispatch = {
  matched_at?: number
  duplicates?: number
  last_duplicate?: number
  reason?: string
  rule: number
  trace?: Attempt[]
}
const names = {
  received: ['短信时间', 'Message time'],
  observed: ['NAS 收到并同步短信', 'NAS observed SMS'],
  node_gated: ['该线路未授权 NAS 转发，已跳过', 'NAS not authorized to forward. Skipped'],
  otp_gated: ['验证码转发条件未通过，已跳过', 'Verification policy prevented forwarding'],
  no_channel: ['NAS 没有可用的短信规则转发通道，已跳过', 'No eligible NAS rule channels. Skipped'],
  nas: ['允许 NAS 评估转发规则', 'NAS forwarding evaluation allowed'],
  match: ['命中规则', 'Matched rule'],
  fallback: ['切换至备用通道', 'Switching to backup'],
  default: ['默认策略', 'Default policy'],
  duplicate: ['重复事件已忽略', 'Repeated events ignored'],
  paused: ['线路已暂停或在静默时段', 'Paused or quiet hours'],
  backup: ['备用', 'Backup'],
  sending: ['开始推送', 'Dispatch started'],
  accepted: ['通道已接受', 'Accepted by channel'],
  expired: ['已过期', 'Expired'],
  failed: ['失败', 'Failed'],
  unknown: ['未确认', 'Unconfirmed'],
  cancelled: ['取消', 'Cancelled'],
  retry: ['等待重试', 'Waiting to retry'],
  pending: ['下次重试', 'Next retry'],
  offline: ['无法连接', 'Unavailable'],
  credential: ['凭据不可用', 'Credential unavailable'],
  rejected: ['服务商拒绝', 'Provider rejected'],
  http: ['HTTP 错误', 'HTTP error'],
  nkn_disabled: ['NKN 已关闭', 'NKN disabled'],
  transport: ['网络不可用', 'No transport'],
  interrupted: ['进程中断', 'Interrupted'],
  ttl: ['超过转发期限', 'Lifetime exceeded'],
  unconfirmed: ['响应不确定', 'Unconfirmed response'],
  changed: ['配置变更', 'Configuration changed'],
  unavailable: ['通道不可用', 'No channel'],
  invalid: ['配置无效', 'Invalid configuration'],
  capacity: ['队列已满', 'Queue full'],
  rule: ['规则过滤', 'Filtered'],
  nodeQueued: ['棒子转发入队', 'Queued on stick'],
  nodeRetry: ['棒子重新入队', 'Requeued on stick'],
  node: ['棒子转发回执', 'Stick dispatch evidence'],
  queued: ['排队', 'Queued'],
  in_flight: ['推送中', 'In progress'],
  confirmed: ['已接受', 'Accepted'],
  nodeTime: ['棒子最近一次通道确认', 'Last channel acceptance on stick'],
  other: ['未知', 'Unknown'],
} as const
const providers = [
  'webhook',
  'dingtalk',
  'feishu',
  'wecom',
  'serverchan',
  'pushplus',
  'nkn',
  'bark',
  'telegram',
  'gotify',
  'email',
]
const positive = (x?: number): x is number =>
  x != null && Number.isSafeInteger(x) && x > 0 && x <= 253402300800000
export function smsTimeline(data: unknown, admin: boolean, zh: boolean): Entry[] {
  const e = data as { direction?: string; timeline?: Timeline; dispatches?: Dispatch[] }
  if (!admin || e?.direction !== 'incoming' || !e.timeline) return []
  const label = (key?: string) =>
    key && Object.hasOwn(names, key)
      ? names[key as keyof typeof names][zh ? 0 : 1]
      : names.other[zh ? 0 : 1]
  const items: Entry[] = []
  const add = (at: number | undefined, text: string) => {
    if (positive(at)) items.push({ at, text })
  }
  const t = e.timeline
  if (t.received) add(Date.parse(t.received), label('received'))
  if (t.observed) add(Date.parse(t.observed), label('observed'))
  if (t.gate) add(t.gate_at, label(t.gate))
  if (t.node) {
    const n = t.node
    const totals = (['queued', 'in_flight', 'confirmed', 'failed', 'unknown', 'cancelled'] as const)
      .filter((key) => positive(n[key]))
      .map((k) => label(k) + ' ' + n[k])
    const kind = n.channel && providers.includes(n.channel) ? ' · ' + n.channel.toUpperCase() : ''
    const match = positive(n.rule) && n.rule <= 4096 ? ' · ' + label('match') + ' ' + n.rule : ''
    if (positive(n.first_queued)) add(n.first_queued * 1000, label('nodeQueued') + kind + match)
    if (positive(n.last_requeued)) add(n.last_requeued * 1000, label('nodeRetry') + kind)
    if (totals.length) add(t.node_at, label('node') + kind + ' · ' + totals.join(' / '))
    if (positive(n.last_confirmed) && positive(n.confirmed))
      add(n.last_confirmed * 1000, label('nodeTime') + kind)
  }
  if (Array.isArray(e.dispatches))
    e.dispatches.forEach((job, i) => {
      const name = e.dispatches!.length > 1 ? '#' + (i + 1) + ' · ' : ''
      const skip = job.reason && !job.trace?.length ? ' · ' + label(job.reason) : ''
      add(
        job.matched_at,
        name + (positive(job.rule) ? label('match') + ' ' + job.rule : label('default')) + skip
      )
      if (positive(job.duplicates))
        add(job.last_duplicate, name + label('duplicate') + ' × ' + job.duplicates)
      if (!Array.isArray(job.trace)) return
      for (const a of job.trace) {
        if (!a || !positive(a.started) || !positive(a.number)) continue
        const c = providers.includes(a.channel) ? a.channel.toUpperCase() : label('other')
        const prefix = name + c + (a.backup ? ' · ' + label('backup') : '') + ' · ' + a.number + ' · '
        add(a.started, prefix + label('sending'))
        if (positive(a.finished)) {
          const elapsed =
            a.finished >= a.started ? ' · ' + ((a.finished - a.started) / 1000).toFixed(2) + ' s' : ''
          add(a.finished, prefix + label(a.result) + (a.reason ? ' · ' + label(a.reason) : '') + elapsed)
        }
        if (a.result === 'retry' && a === job.trace.at(-1) && positive(a.next))
          add(a.next * 1000, label('pending'))
      }
    })
  return items.sort((a, b) => a.at - b.at)
}
export function smsTimelineCopy(zh: boolean) {
  return zh
    ? {
        title: '转发时间线',
        note: '通道确认只表示服务端接受请求。手机送达与阅读状态需另行核实。不同设备的时钟可能有偏差。',
      }
    : {
        title: 'Forwarding timeline',
        note: 'Channel acceptance does not confirm handset delivery or reading. Device clocks may differ.',
      }
}
