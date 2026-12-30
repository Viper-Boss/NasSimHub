const words = {
  title: ['骚扰来电识别', 'Spam screening'],
  priority: ['白名单优先。识别结果和拒接原因记录在网关事件中，仅显示号码尾三位。', 'Exceptions take priority. Gateway events show the reason and only the last three digits.'],
  directory: ['本地号码库，每行一个，最多 5000 个', 'Local directory, one per line, up to 5,000'],
  number: ['标记号码', 'Marked number'],
  category: ['标记类别', 'Category'],
  spam: ['骚扰', 'Spam'],
  fraud: ['疑似诈骗', 'Suspected fraud'],
  marketing: ['推销', 'Marketing'],
  remove: ['移除', 'Remove'],
  add: ['添加人工标记', 'Mark a caller'],
  rejectLocal: ['拒接本地号码库和人工标记的号码', 'Reject local matches and marked callers'],
  lookup: ['允许第三方查询陌生来电', 'Allow external lookups for unknown callers'],
  privacy: ['仅发送号码的 SHA-256 摘要，服务方仍可能推算出号码。查询失败时只使用本地规则。', 'Only a SHA-256 digest is shared. The provider could still infer the number. Lookup failures leave local rules in effect.'],
  provider: ['服务端尚未配置 NASSIMHUB_SPAM_URL。', 'Set NASSIMHUB_SPAM_URL on the server first.'],
  rejectRemote: ['拒接第三方标为骚扰、推销或疑似诈骗的来电', 'Reject external spam, marketing or suspected fraud matches'],
  consent: ['请先在 AI 隐私设置中授权线路。助理和第三方查询仅处理已授权线路。', 'Allow lines in AI privacy first. The assistant and lookups run only on allowed lines.'],
  configure: ['请使用本机回环地址配置 NASSIMHUB_LOCAL_TTS_URL 和 NASSIMHUB_LOCAL_ASR_URL。也可共用本机 NASSIMHUB_AI_BASE_URL。', 'Set NASSIMHUB_LOCAL_TTS_URL and NASSIMHUB_LOCAL_ASR_URL or a shared NASSIMHUB_AI_BASE_URL to loopback services.'],
  disclosure: ['系统先说明助理身份和录音用途。本机转写和摘要，外部只推送事项类别。管理员可在通话栏接管，接管后丢弃未完成的留言。', 'The assistant discloses recording. Audio and summaries stay local. Notifications contain only categories. Admin takeover in the call bar discards the partial message.'],
  scope: ['电话助理和第三方识别仅在当前管理员已授权的 AI 线路上生效。', 'The assistant and external lookups only apply to lines approved for AI by the saving administrator.'],
  takeover: ['接管助理通话', 'Take over from assistant'],
} as const

export function screeningWord(locale:string, key:keyof typeof words) {
  return words[key][locale.startsWith('zh') ? 0 : 1]
}
