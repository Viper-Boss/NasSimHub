import { i18n } from './index'

const words = {
  title: ['RustSimHub 局域网配对', 'RustSimHub LAN pairing'],
  guide: ['在棒子后台「客户端授权」点击「允许配对 5 分钟」。填写棒子的 HTTPS 地址和已核对的设备公钥。提交后，在棒子后台刷新申请列表，核对 NAS 公钥并批准。', 'Open the five-minute pairing window in the stick’s client authorization panel. Enter its HTTPS address and verified device public key. Submit, then refresh the stick’s requests and approve the matching NAS public key.'],
  origin: ['棒子的局域网 HTTPS 地址', 'Stick’s LAN HTTPS address'],
  deviceKey: ['设备公钥（64 位十六进制）', 'Device public key (64 hex digits)'],
  trust: ['自签名证书', 'Self-signed certificate'],
  certificate: ['HTTPS 证书 SHA‑256 指纹', 'HTTPS certificate SHA‑256 fingerprint'],
  certHelp: ['如果使用自签名证书，从你信任的设备入口获取证书指纹并填写。', 'For a self-signed certificate, enter its fingerprint from a trusted device connection.'],
  submit: ['提交配对申请', 'Request pairing'],
  scopes: ['配对只申请读取状态的权限。', 'The pairing requests read-only status access.'],
  loading: ['正在连接棒子…', 'Connecting to the stick…'],
  checked: ['已配对 · 上次验证', 'Paired · Last verified'],
  pending: ['等待棒子端批准', 'Waiting for approval on the stick'],
  unconfirmed: ['申请尚未确认，可重新提交或检查批准结果', 'Request unconfirmed. Retry or check approval.'],
  nasKey: ['在棒子后台核对这把 NAS 公钥', 'Match this NAS public key on the stick'],
  receipt: ['申请编号', 'Request ID'],
  verify: ['验证配对结果', 'Verify pairing'],
  copy: ['复制公钥', 'Copy public key'],
  copied: ['已复制公钥。', 'Public key copied.'],
  remove: ['移除本机记录', 'Remove local record'],
  removeTitle: ['移除本机记录？如需撤销授权，请同时在棒子后台撤销这把 NAS 公钥。', 'Remove the local record? Revoke this NAS public key on the stick to remove the authorization there.'],
  empty: ['暂无局域网配对记录。', 'No LAN pairings yet.'],
  demo: ['演示模式下无法与真实设备配对。', 'Pairing is unavailable in demo mode.'],
  retry: ['重新读取记录', 'Reload pairings'],
  lan_unavailable: ['当前网关没有可用的配对存储。', 'Pairing storage is unavailable.'],
  lan_storage: ['无法读取或保存本机配对记录。', 'Could not read or save the local pairing record.'],
  lan_busy: ['已有配对操作进行中，请稍后再试。', 'Another pairing operation is running.'],
  lan_invalid: ['请输入局域网 HTTPS 地址、64 位设备公钥及正确的证书指纹。', 'Check the LAN HTTPS address, device key and certificate fingerprint.'],
  lan_limit: ['已达到 16 台设备的上限。', 'The 16-device limit has been reached.'],
  lan_denied: ['棒子尚未授权。请确认配对窗口已开启，或批准申请后再验证。', 'The stick has not authorized this key. Open the window or approve the request and verify again.'],
  lan_trust: ['证书指纹、设备公钥或签名不匹配。请在棒子端核对。', 'The certificate, device key or signature did not match. Verify it on the stick.'],
  lan_protocol: ['棒子未返回兼容的配对响应，请核对 HTTPS 地址和固件。', 'The stick did not return a compatible pairing response. Check its HTTPS address and firmware.'],
  lan_connect: ['连接失败。请确认网关能访问棒子的 HTTPS 地址，并核对证书信任设置。', 'Check that the gateway can reach the HTTPS address and trusts the stick’s certificate.'],
  lan_missing: ['配对记录已移除。', 'Pairing record was removed.'],
  error: ['操作未确认，请检查后重试。', 'The operation could not be confirmed. Check and retry.'],
} as const

export function lanWord(key: string) {
  return (words[key as keyof typeof words] ?? words.error)[String(i18n.global.locale.value).startsWith('zh') ? 0 : 1]
}
