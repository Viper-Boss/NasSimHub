export function phoneWords(locale: string) {
  return locale.startsWith('zh') ? {
    switchFailed:'原通话已保持，目标通话未确认恢复。请核对线路后手动恢复。',
    mailbox: '语音信箱', hold: '保持通话', resume: '恢复通话', held: '通话已保持', waiting: '另一张卡有来电',
    help: '保持会暂停本机双向音频，线路仍在通话中，可能继续计费。仅支持不同 SIM 间切换。',
    unavailable: '当前线路未提供可保持的网页音频，无法切换。', more: '转接', cancel: '取消', desk: '转到座机',
    offer: '转到网页或手机', invite: '邀请接听', code: '六位接力码', extension: '分机号',
    hint: '在另一台设备上打开本通话，获取接力码。接通前请勿挂断。', sent: '等待对方接听，原通话继续。',
    failed: '操作未确认，请核对通话和线路状态。', switch: '切换到', busy: '正在处理…', offered:'接力邀请已开启',
    heldHint:'保持期间双向音频已暂停。请勿关闭网页。',current:'当前通话', waitHint:'先保持当前通话，再选择要接听的来电。'
  } : {
    switchFailed:'The original call was held. Check both lines before resuming manually.',
    mailbox:'Voicemail',hold:'Hold',resume:'Resume',held:'On hold',waiting:'Incoming call on another SIM',
    help:'Hold pauses local audio in both directions. Charges may continue. Switching requires separate SIMs.',
    unavailable:'This line has no browser audio available for hold.',more:'Transfer',cancel:'Cancel',desk:'Transfer to desk',
    offer:'Move to web or mobile',invite:'Invite',code:'Six-digit code',extension:'Extension',
    hint:'Open the call on the other device and request a code. Stay connected until it answers.',sent:'Waiting for an answer. This call continues.',
    failed:'Action not confirmed. Check the call and line status.',switch:'Switch to',busy:'Working…',offered:'Transfer window open',
    heldHint:'Audio suspended in both directions. Keep this page open.',current:'Current call',waitHint:'Hold this call before answering another one.'
  }
}
