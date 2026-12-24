const zh = {
  critical: '温度已达 90°C，请立即检查散热，暂缓升级。',
  hot: '温度已达 75°C，请检查通风和设备间距。',
  risk: '疑似耗电偏高 · CPU ≥70% 且温度 ≥75°C 已持续',
  delta: '分钟，温度变化',
  hint: '请核对通话、升级或后台任务。根据连续样本推断，无功率读数。'
}
const en: typeof zh = {
  critical: 'At least 90°C. Check cooling immediately and defer updates.',
  hot: 'At least 75°C. Check ventilation and spacing.',
  risk: 'Possible high power use · CPU ≥70% and temperature ≥75°C for',
  delta: 'min · Δ',
  hint: 'Check calls, upgrades and background work. Based on samples, not measured watts.'
}
export const thermalWords = (locale: string) => locale.startsWith('zh') ? zh : en
