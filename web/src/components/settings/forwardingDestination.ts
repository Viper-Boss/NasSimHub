import type { ForwarderChannel, ForwarderSettings } from '../../api/client'

export const forwarderKinds = ['webhook', 'dingtalk', 'wecom', 'feishu', 'serverchan', 'pushplus', 'nkn'] as const
export const managedSeed = 'HOMESIM_MANAGED_NKN'
export type ForwarderKind = ForwarderChannel['type']

// This gateway error has no distinct error code in the HTTP response.
export function isNknDisabled(message: string): boolean {
  return message.includes('NKN 网络已关闭')
}

// PUT replaces the whole collection. Refuse incompatible responses instead of
// silently removing a target or subscription the current UI cannot represent.
export function supportedSettings(settings: ForwarderSettings): boolean {
  const ids = new Set<string>()
  return Number.isSafeInteger(settings.revision) && settings.revision > 0 &&
    Array.isArray(settings.forwarders) && settings.forwarders.every(item => {
      if (!item || typeof item.id !== 'string' || !item.id || ids.has(item.id) ||
          !forwarderKinds.includes(item.type) || typeof item.name !== 'string' ||
          typeof item.enabled !== 'boolean' || !Array.isArray(item.events) ||
          !item.events.length || !item.events.every(event => event === 'sms') ||
          !item.config || typeof item.config !== 'object' || Array.isArray(item.config) ||
          !Object.entries(item.config).every(([key, value]) =>
            typeof value === (key === 'secret_set' ? 'boolean' : 'string'))) return false
      ids.add(item.id)
      return true
    })
}

export function usesWebhook(kind: ForwarderKind): boolean {
  return kind === 'webhook' || Object.hasOwn(robots, kind)
}

const utf8 = new TextEncoder()
const bytes = (value: string) => utf8.encode(value).length

// RustSimHub forwarding.js accepts either robot credentials or a full webhook.
// NasSimHub stores the HTTPS destination, so expand bare credentials locally.
const robots = {
  dingtalk: 'https://oapi.dingtalk.com/robot/send?access_token=',
  wecom: 'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=',
  feishu: 'https://open.feishu.cn/open-apis/bot/v2/hook/'
} as const

export function destinationURL(kind: ForwarderChannel['type'], input: string, storedURL?: string): string | null {
  const value = input.trim()
  if (kind === 'feishu' && (value === '.' || value === '..')) return null
  if (Object.hasOwn(robots, kind) && /^[A-Za-z0-9._-]{1,128}$/.test(value)) {
    return robots[kind as keyof typeof robots] + value
  }
  if (!/^https:\/\/[^/]/i.test(value) || /[\s\\]/.test(value) || value.includes('#') ||
      /%(?![\da-f]{2})/i.test(value) || bytes(value) > 1024 ||
      Array.from(value).some(c => c.charCodeAt(0) < 32 || c.charCodeAt(0) === 127)) return null
  try {
    const url = new URL(value)
    if (!url.hostname || url.username || url.password || /^https:\/\/[^/?#]*@/i.test(value)) return null
    if (!Object.hasOwn(robots, kind) || value === storedURL) return value
    const endpoint = new URL(robots[kind as keyof typeof robots])
    if (url.origin !== endpoint.origin) return null
    if (kind === 'feishu') {
      if (!url.pathname.startsWith(endpoint.pathname)) return null
      return /^[A-Za-z0-9._-]{1,128}$/.test(url.pathname.slice(endpoint.pathname.length)) ? value : null
    }
    const key = kind === 'dingtalk' ? 'access_token' : 'key'
    const tokens = url.searchParams.getAll(key)
    return url.pathname === endpoint.pathname && tokens.length === 1 && /^[A-Za-z0-9._-]{1,128}$/.test(tokens[0]!) ? value : null
  } catch {
    return null
  }
}

type ValidationIssue = 'name' | 'url' | 'robot' | 'secret' | 'credential' | 'nknRequired' | 'topic' | 'address'

// Keep drafts separate from the gateway snapshot. A saved URL may contain
// credentials, so the edit field starts empty and reuses it on submission.
export function prepareForwarder(item: ForwarderChannel, original?: ForwarderChannel):
  { channel: ForwarderChannel } | { issue: ValidationIssue } {
  const name = item.name.trim()
  if (!name || bytes(name) > 64) return { issue: 'name' }
  const config = { ...item.config }
  if (usesWebhook(item.type)) {
    const stored = original?.config.webhook_url
    const url = destinationURL(item.type, config.webhook_url?.trim() || stored || '', stored)
    if (!url) return { issue: item.type === 'webhook' ? 'url' : 'robot' }
    config.webhook_url = url
    if (item.type === 'dingtalk' && config.secret) {
      config.secret = config.secret.trim()
      if (bytes(config.secret) > 128 || /\s/.test(config.secret)) return { issue: 'secret' }
    }
  } else {
    const ref = config.credential_ref?.trim() || ''
    if (!ref || bytes(ref) > 128 || /[\s=]/.test(ref) ||
        (ref !== original?.config.credential_ref && (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(ref) ||
         /^(?:[a-f0-9]{32}|[a-f0-9]{64}|SCT\d+T\w+)$/i.test(ref)))) return { issue: 'credential' }
    config.credential_ref = ref
    if (item.type === 'nkn') {
      const topic = config.nkn_topic?.trim() || ''
      const addresses = [...new Set((config.nkn_addresses || '').split(/[\s,;，；]+/).filter(Boolean))]
      if (!topic && !addresses.length) return { issue: 'nknRequired' }
      if (bytes(topic) > 64 || /[\s#]/.test(topic)) return { issue: 'topic' }
      if (addresses.some(address => bytes(address) > 96)) return { issue: 'address' }
      config.nkn_addresses = addresses.join(',')
      config.nkn_topic = topic
    }
  }
  return { channel: { ...item, name, config, events: [...item.events] } }
}
