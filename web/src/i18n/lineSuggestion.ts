const zh = {
  signal: '信号 ', minutes: (n: number) => '剩余 ' + n + ' 分钟', region: '同归属国家/地区 ',
  roaming: '漫游中', current: '当前线路推荐', suggested: '推荐线路', advice: '仅供参考，如需切换请在上方选择。'
}
const en = {
  signal: 'Signal ', minutes: (n: number) => n + ' min left', region: 'Same region ',
  roaming: 'Roaming', current: 'Current line suggested', suggested: 'Suggested line', advice: 'Select the line above to switch. No automatic changes.'
}
export const suggestionCopy = (locale: string) => locale.startsWith('zh') ? zh : en
