// Never turn the local display limit into an issuer-supplied validity period.
export function statedLifetime(text: string) {
  let lifetime = 0
  for (const m of text
    .slice(0, 12000)
    .matchAll(
      /(?:有效期?(?:为)?[：:]?|\bvalid for|\bexpires? in)?\s*(\d{1,6})\s*(分钟|小时|秒钟?|minutes?|mins?|seconds?|secs?|hours?)\s*(内有效|后失效|内使用|内输入|内完成|有效|后过期|内过期)?/gi
    )) {
    if (!m[3] && !/有效|valid|expire/i.test(m[0])) continue
    const seconds =
      Number(m[1]) * (/^(小时|h)/i.test(m[2] || '') ? 3600 : /^(分|m)/i.test(m[2] || '') ? 60 : 1)
    if (seconds > 0 && seconds <= 86400 && (!lifetime || seconds < lifetime)) lifetime = seconds
  }
  return lifetime
}
export function codeExpiry(text: string, timestamp: string) {
  const at = Date.parse(timestamp)
  if (!Number.isFinite(at)) return 0
  return at + (statedLifetime(text) || 300) * 1000
}
export function liveCode(expires: number, timestamp: string, now: number) {
  return expires > now && Date.parse(timestamp) <= now + 30000
}
