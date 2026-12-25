const zh = {
  title: '界面主题', hint: '保存在当前浏览器，对所有页面生效。每个主题都有浅色和深色。',
  failed: '主题没有加载成功，已保留原来的主题。请检查网络后重试。',
  classic: ['经典', '原来的深蓝界面'], cards: ['卡册', '每条线路是一张 SIM 卡'],
  night: ['夜航', '深色和地球，没有多余的框'], signal: ['大字', '最新验证码占满首屏'],
  lines: '线路', manage: '管理这条线路', filtering: '只看 {line}', showAll: '看全部线路',
  codes: '验证码', noCodes: '还没有收到验证码', codeFrom: '{source}的验证码', justNow: '最近 24 小时收到',
  allOnline: '{count} 条线路都在线', someOnline: '{count} 条线路在线，共 {total} 条', noLine: '没有在线的线路',
  ready: '{message} 条能收发短信，{call} 条能打电话', unread: '{count} 条未读短信', allRead: '短信都看完了',
  recent: '最近动态', messages: '最近短信', reply: '回复', call: '回拨', open: '查看', missed: '未接来电：{name}'
}
type Copy = typeof zh
const en: Copy = {
  title: 'Theme', hint: 'Saved in this browser and used on every page. Each theme has a light and a dark version.',
  failed: 'The theme could not be loaded, so the previous one was kept. Check your connection and try again.',
  classic: ['Classic', 'The original midnight blue'], cards: ['Cards', 'Every line is a SIM card'],
  night: ['Night', 'Dark, with the globe and fewer boxes'], signal: ['Signal', 'The latest code fills the screen'],
  lines: 'Lines', manage: 'Manage this line', filtering: 'Showing {line}', showAll: 'Show all lines',
  codes: 'Verification codes', noCodes: 'No codes yet', codeFrom: 'Code from {source}', justNow: 'Last 24 hours',
  allOnline: 'All {count} lines online', someOnline: '{count} of {total} lines online', noLine: 'No line is online',
  ready: '{message} ready for messages, {call} for calls', unread: '{count} unread messages', allRead: 'All messages read',
  recent: 'Recent activity', messages: 'Recent messages', reply: 'Reply', call: 'Call back', open: 'Open', missed: 'Missed call: {name}'
}
export const skinCopy = (locale: string): Copy => (locale.startsWith('zh') ? zh : en)
export const fill = (text: string, values: Record<string, string | number>) =>
  text.replace(/\{(\w+)\}/g, (_, key: string) => String(values[key] ?? ''))
