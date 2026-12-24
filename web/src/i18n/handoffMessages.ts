const copy = {
  dial: ['在通话中的座机上按', 'On the desk phone in this call, dial'],
  invited: ['座机已授权，接听后将切换到此网页。', 'Desk phone approved. Accept to move the call here.'],
  connecting: ['正在连接网页音频…', 'Connecting browser audio…'],
  creating: ['正在申请…', 'Requesting…'],
  expired: ['转接已过期', 'Transfer expired'],
  failed: ['转接失败，请检查麦克风权限和网络后重试。', 'Transfer failed. Check microphone access and connectivity.'],
  create: ['获取座机转接码', 'Get desk phone transfer code'],
  audio: ['启用声音', 'Enable audio'],
  accept: ['在网页接听', 'Accept here'],
  cancel: ['取消转接', 'Cancel transfer'],
  expires: ['{s} 秒内有效', 'Expires in {s}s']
}

export function handoffWord(locale: string, key: keyof typeof copy): string {
  return copy[key][locale.toLowerCase().startsWith('zh') ? 0 : 1]!
}
