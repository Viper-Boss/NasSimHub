import type { SettingsSection } from './settingsNavigation'

export const directoryCopy = (locale: string) => locale.startsWith('zh') ? {
  level: '设置层级', all: '全部', basic: '基础', advanced: '高级', scope: '生效范围',
  account: '当前账号', line: '单条线路', global: '全局', browser: '本机浏览器',
  search: '搜索全部可用设置', matches: '项匹配'
} : {
  level: 'Settings level', all: 'All', basic: 'Basic', advanced: 'Advanced', scope: 'Applies to',
  account: 'Account', line: 'Line', global: 'Global', browser: 'Browser',
  search: 'Search all available settings', matches: 'matches'
}

export type DirectoryLevel = 'all' | 'basic' | 'advanced'
type Scope = 'account' | 'line' | 'global' | 'browser'
type Category = { scope: Scope[]; advanced?: boolean; keywords?: string }

// One row per route. The calling view filters by permissions before consulting this map.
export const directory: Record<SettingsSection, Category> = {
  preferences: { scope: ['account', 'browser'], keywords: '外观 风格 模式 皮肤 主题 浅色 深色 黑色 强调色 配色 动效 动画 OLED 语言 默认线路 跟随系统 appearance color accent theme skin language default line reduce motion' },
  security: { scope: ['account'], keywords: '会话 退出设备 登录安全 密码 password sessions logout' },
  users: { scope: ['global'], advanced: true, keywords: '成员 授权 权限 角色 members permissions' },
  contacts: { scope: ['account'], keywords: '通讯录 备份 同步 address book sync' },
  forwarding: { scope: ['account', 'line', 'global'], keywords: '转发 推送 通知 规则 notify rules' },
  audio: { scope: ['browser', 'account'], keywords: '音量 设备 扬声器 麦克风 耳机 回放 录音 铃声 volume headset playback' },
  'call-services': { scope: ['line'], advanced: true, keywords: '转移 呼叫等待 来电显示 waiting diversion' },
  'call-integrations': { scope: ['global'], advanced: true, keywords: '拦截 黑名单 AI 录音 自动接听 recording blocklist' },
  devices: { scope: ['line'], keywords: '网络 SIM 卡 号码 流量 PIN PUK APN USSD carrier roaming' },
  pairing: { scope: ['account'], keywords: '手机 扫码 配对 二维码 iPhone QR code' },
  'node-pairing': { scope: ['global', 'line'], keywords: '棒子 节点 接管 绑定 RustSimHub pair' },
  sip: { scope: ['global', 'line'], advanced: true, keywords: '座机 分机 振铃组 extension SIP' },
  airsim: { scope: ['global', 'line'], advanced: true },
  f50: { scope: ['global'], advanced: true },
  'rustsimhub-bluetooth': { scope: ['global'], advanced: true },
  'net-switches': { scope: ['global'] },
  connectivity: { scope: ['global'], advanced: true, keywords: '证书 域名 HTTPS Cloudflare certificate' },
  direct: { scope: ['global'], advanced: true },
  wireguard: { scope: ['global'], advanced: true },
  'nkn-node': { scope: ['global'], advanced: true },
  'nkn-network': { scope: ['global'], advanced: true },
  dht: { scope: ['global'], advanced: true },
  diagnostics: { scope: ['global'], advanced: true, keywords: '诊断 自检 日志 日志包 排障 logs health' },
  about: { scope: ['global'], keywords: '系统版本 更新 升级 upgrade version' }
}
