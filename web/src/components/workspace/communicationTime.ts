const beijing = new Intl.DateTimeFormat('zh-CN', {
  timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit',
  hour: '2-digit', minute: '2-digit', hourCycle: 'h23'
})

// Use the offset at the event itself, not today's. DST can change between
// creating the task and dispatching it, and a date can cross midnight.
export function homeTime(value: string, label = '北京'): string {
  const date = new Date(value)
  return Number.isFinite(date.getTime()) && date.getTimezoneOffset() !== -480
    ? label + ' ' + beijing.format(date)
    : ''
}

export function localTimeInput(date: Date): string {
  return new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 16)
}

export function parseLocalSchedule(value: string): string {
  const date = new Date(value)
  // Reject browser-normalized nonexistent times during a daylight-saving jump.
  if (!Number.isFinite(date.getTime()) || localTimeInput(date) !== value) return ''
  return date.toISOString()
}
