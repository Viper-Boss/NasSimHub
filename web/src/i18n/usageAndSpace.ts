const words = {
  alerts: ['本卡流量提醒', 'SIM usage alerts'],
  storage: ['无法保存，仅本次查看有效。', 'Storage unavailable. Changes apply to this view only.'],
  monthly: ['本月收发已达', 'Monthly usage reached'],
  reached: ['收发速率达到', 'Traffic reached'],
  dismiss: ['知道了', 'Dismiss'],
  stale: ['采样过期，暂停判断。', 'Stale data. Alerts paused.'],
  waiting: ['等待流量和速率采样。', 'Waiting for usage and rate samples.'],
  usageMissing: ['尚无本月流量读数。', 'Monthly usage unavailable.'],
  speedMissing: ['等待连续的速率采样。', 'Waiting for consecutive rate samples.'],
  thresholds: ['提醒阈值', 'Thresholds'],
  usage: ['本月总量', 'Monthly total'],
  speed: ['突增速率', 'Peak rate'],
  hint: ['填 0 关闭单项，至少保留一项。', 'Use 0 to disable one threshold. Keep at least one active.'],
  apply: ['应用', 'Apply'],
  where: ['按 NAS 上报的收发合计，仅在本页提醒。', 'Uses combined traffic reported by the NAS. Alerts appear only here.'],
  unknown: ['未知', 'Unknown'],
  title: ['升级空间预览', 'Storage preview'],
  dataFree: ['数据卷可用', 'Data volume free'],
  appFree: ['应用区可用', 'App space free'],
  low: ['空间紧张', 'Low space'],
  size: ['安装包大小', 'Package size'],
  after: ['扣除一份包后', 'After one package'],
  keep: ['需保留当前版本', 'Keep for fallback'],
  reclaim: ['可回收空间', 'Reclaimable'],
  hubNote: ['备份卷需超过 528 MiB，另需留出备份和解压空间。数据卷、备份卷和安装目录可能分开。', 'Backups need over 528 MiB plus variable backup space. Data, backups and installation may use different volumes. Extraction size is unknown.'],
  appNote: ['仅按包大小估算，不含临时文件。应用区余量在 32 MiB 及以下时会告警。', 'The estimate excludes temporary files. The app partition warns at 32 MiB or less.'],
  retained: ['未上报回退副本清单。请保留回退版本，预览不会清理文件。', 'Rollback inventory is unavailable. Keep existing rollback copies. Preview deletes nothing.'],
  noCard: ['卡身份未确认，无法设置提醒。', 'SIM identity unavailable. Alerts disabled.'],
} as const

export function usageWord(locale: string, key: keyof typeof words) {
  return words[key][locale.startsWith('zh') ? 0 : 1]
}
