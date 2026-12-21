export type CallRecoveryReason =
  | 'lease_lost'
  | 'sim_changed'
  | 'call_ended'
  | 'pcm_disconnected'
  | 'rebuild_failed'

export interface CallRecoveryCopy {
  recovering: string
  recovered: string
  ended: string
  leaseLost: string
  simChanged: string
  pcmDisconnected: string
  rebuildFailed: string
}

const zh: CallRecoveryCopy = {
  recovering: '恢复中',
  recovered: '已恢复',
  ended: '通话已结束',
  leaseLost: '通话控制权已失效',
  simChanged: 'SIM 卡已更换',
  pcmDisconnected: '设备音频连接中断',
  rebuildFailed: '音频通道重建失败'
}

const en: CallRecoveryCopy = {
  recovering: 'Recovering',
  recovered: 'Recovered',
  ended: 'Call ended',
  leaseLost: 'Call control expired',
  simChanged: 'SIM card changed',
  pcmDisconnected: 'Device audio link interrupted',
  rebuildFailed: 'Failed to rebuild audio channel'
}

export function callRecoveryCopy(locale = 'zh-CN'): CallRecoveryCopy {
  return locale.toLowerCase().startsWith('zh') ? zh : en
}

export function formatCallRecoveryFailure(reason: CallRecoveryReason, locale = 'zh-CN'): string {
  const copy = callRecoveryCopy(locale)
  switch (reason) {
    case 'lease_lost':
      return copy.leaseLost
    case 'sim_changed':
      return copy.simChanged
    case 'call_ended':
      return copy.ended
    case 'pcm_disconnected':
      return copy.pcmDisconnected
    case 'rebuild_failed':
      return copy.rebuildFailed
  }
}
