const copy = {
  dial: ['座机按下方按键，网页或手机只输入中间六位数字', 'On a desk phone dial the sequence. On web or mobile enter only the six digits.'],
  invited: ['原设备已授权，接听后将切换到此网页。', 'Source approved. Accept to move the call here.'],
  connecting: ['正在连接网页音频…', 'Connecting browser audio…'],
  creating: ['正在申请…', 'Requesting…'],
  expired: ['转接已过期', 'Transfer expired'],
  failed: ['转接失败，请检查麦克风权限和网络后重试。', 'Transfer failed. Check microphone access and connectivity.'],
  create: ['获取接力码', 'Get transfer code'],
  audio: ['启用声音', 'Enable audio'],
  accept: ['在网页接听', 'Accept here'],
  cancel: ['取消转接', 'Cancel transfer'],
  expires: ['{s} 秒内有效', 'Expires in {s}s']
}

export function handoffWord(locale: string, key: keyof typeof copy): string {
  return copy[key][locale.toLowerCase().startsWith('zh') ? 0 : 1]!
}
