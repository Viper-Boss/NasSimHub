import { issues } from './fleetHealth'
import type { Vitals } from '../state/moduleContacts'

const zh = {
  roaming: '漫游中', probe: '重新检测 IMS', retryProbe: '请确认设备已升级、线路空闲，再重试。', interfaceHint: '当前基带未开放 IMS 查询，无法确认 VoLTE 注册状态。', shortMissing: '无接口',
  title: 'SIM 节点健康趋势', active: '已连接', offline: '已离线', wait: '正在读取设备数据…',
  online: '连续在线', temperature: '温度', signal: '信号质量（%）', rsrp: 'LTE 参考信号功率（RSRP）', memory: '内存占用', free: '应用可用空间',
  danger: '需留意', quiet: '暂无设备告警', noSamples: '暂无样本', hint: '逐卡显示 NAS 最近收到的 120 个样本，通常每 15 秒一次。空白处无有效读数，信号强度不代表网络延迟。',
  no_imsa: '设备未提供 IMS 接口', error: '检测异常', registering: '注册中', checking: '检测中', unavailable: '已注册，语音待确认',
  ims: '同一张卡的最近检测结果，通话中以实际承载为准', unknown: '暂无检测记录', unregistered: '未注册',
  hours: '小时', days: '天', minutes: '分', seconds: '秒', retry: '重试', swapped: '线路信息更新中',
  failed: '暂时无法读取节点状态', sample: '最新样本', range: '最低 / 最高', refresh: '刷新',
  other: '其他告警', node: '节点', select: '选择线路', awaiting: '等待读数', weak: '当前蜂窝信号较弱',
  sampled: '采样', missing: '最近未上报', stale: '仅显示历史样本'
}

const en: typeof zh = {
  roaming: 'Roaming', probe: 'Recheck IMS', retryProbe: 'Check firmware and wait until the line is idle.', interfaceHint: 'The modem does not expose IMS status. VoLTE is unconfirmed.', shortMissing: 'N/A',
  title: 'SIM node health trends', active: 'Connected', offline: 'Offline', wait: 'Loading devices…',
  online: 'Online for', temperature: 'Temperature', signal: 'Signal quality (%)', rsrp: 'LTE reference power (RSRP)', memory: 'Memory used', free: 'Free app space',
  danger: 'Check', quiet: 'No device alerts', noSamples: 'No samples', hint: 'Up to 120 recent samples per SIM, usually every 15 seconds. Gaps mean no valid reading. Signal strength is not network latency.',
  no_imsa: 'IMS interface unavailable', error: 'Check failed', registering: 'Registering', checking: 'Checking', unavailable: 'Registered, voice unconfirmed',
  ims: 'Last check on this SIM. Active calls use the observed bearer.', unknown: 'Not verified', unregistered: 'Not registered',
  hours: 'h', days: 'd', minutes: 'm', seconds: 's', retry: 'Retry', swapped: 'Updating SIM information',
  failed: 'Node status unavailable', sample: 'Last sample', range: 'Min / Max', refresh: 'Refresh',
  other: 'Other alert', node: 'Node', select: 'Select a line', awaiting: 'Awaiting data', weak: 'Weak cellular signal',
  sampled: 'Samples', missing: 'No recent reading', stale: 'Historical samples only'
}

export const vitalsWords = (locale: string) => locale.startsWith('zh') ? zh : en

export function signalGrade(bars: number, locale: string) {
  return (locale.startsWith('zh') ? ['极弱', '较弱', '一般', '良好', '很强']
    : ['Very weak', 'Weak', 'Fair', 'Good', 'Strong'])[bars]
}

export function elapsed(value: number | null, locale: string) {
  if (value == null || !Number.isFinite(value) || value < 0) return '—'
  const t = vitalsWords(locale)
  if (value < 60) return Math.floor(value) + t.seconds
  if (value < 3600) return Math.floor(value / 60) + t.minutes
  if (value < 86400) return Math.floor(value / 3600) + t.hours + ' ' + Math.floor(value % 3600 / 60) + t.minutes
  return Math.floor(value / 86400) + t.days + ' ' + Math.floor(value % 86400 / 3600) + t.hours
}

export function imsText(value: Vitals['ims'], locale: string) {
  if (value === 'volte') return 'VoLTE'
  if (value === 'vowifi') return 'VoWiFi'
  return vitalsWords(locale)[value]
}

export function homeVoice(v: Vitals, locale: string) {
  if (!v.active) return vitalsWords(locale).offline
  if (!v.registered) return locale.startsWith('zh') ? '未驻网' : 'No network'
  if (['no_imsa', 'unknown', 'unavailable'].includes(v.ims))
    return locale.startsWith('zh') ? 'IMS 待确认' : 'IMS unverified'
  const text = imsText(v.ims, locale)
  return v.ims === 'volte' || v.ims === 'vowifi' ? text : 'IMS ' + text
}

export function warnings(v: Vitals, locale: string) {
  const t = vitalsWords(locale)
  const result = v.alerts.map(k => Object.hasOwn(issues,k) ? issues[k]![locale.startsWith('zh') ? 0 : 1] : t.other)
  if (v.active && v.signal != null && v.signal < 20) result.push(t.weak)
  return [...new Set(result)].join(' · ')
}
