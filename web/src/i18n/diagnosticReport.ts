const copy = {
  preview: ['预览脱敏内容', 'Preview redacted data'],
  close: ['关闭预览', 'Close preview'],
  savePreview: ['下载当前预览', 'Save preview'],
  partial: ['部分数据无法读取，预览仅含可用项目。', 'Some data is unavailable. Only available sections are included.'],
  export: ['导出脱敏诊断', 'Export redacted report'],
  busy: ['正在收集…', 'Collecting…'],
  summary: [
    '仅保存运行状态、匿名线路、通话状态和最近 500 条日志中的告警与错误计数。',
    'Includes service status, anonymous lines, call state and warning and error counts from the latest 500 logs.'
  ],
  privacy: [
    '不含号码、设备标识、地址、密钥、短信或日志原文。JSON 文件仅下载到本机。',
    'Excludes numbers, device IDs, addresses, keys, SMS and log text. The JSON file stays on this device.'
  ],
  success: ['已请求下载脱敏报告。', 'Redacted report download requested.'],
  missingLogs: ['日志不可用，已仅导出运行状态。', 'Logs unavailable. Exported runtime status only.'],
  missingRuntime: ['状态不可用，已仅导出日志统计。', 'Runtime unavailable. Exported log counts only.'],
  failure: ['未能导出，请检查权限和连接后重试。', 'Export failed. Check access and connectivity, then retry.'],
  rawWarning: [
    '日志明细可能包含设备标识和地址。需要分享故障信息时，请改用页面上方的「导出脱敏诊断」。继续下载明细吗？',
    'Detailed logs may contain device IDs and addresses. For sharing, use Export redacted report above. Download detailed logs?'
  ]
} as const

export function reportWord(locale: string, key: keyof typeof copy): string {
  return copy[key][locale.toLowerCase().startsWith('zh') ? 0 : 1]
}
