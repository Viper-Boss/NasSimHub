export {centerLabel,privateText} from './hubEntry'
export const hubTabs = {
  operations: ['运维与通知','Operations'],
  followups: ['通信待办','Follow-ups'],
  health: ['系统自检','Health'],
  fleet: ['多网关','Gateways'],
  quality: ['通话质量','Call quality'],
  upgrades: ['版本升级','Updates'],
  assets: ['SIM 与地图','SIM & map'],
  insights: ['搜索与年报','Search & reports'],
  voice: ['电话秘书','Assistant'],
  backup: ['自动备份','Backups'],
  personal: ['我的首页','My dashboard'],
  companion: ['手机与成员','Mobile & members']
}

export const layoutCopy=(locale:string)=>locale.startsWith('zh')?['首页布局','按账号保存在当前浏览器，恢复默认不会影响通信数据。','网络与主机','通信统计','最近消息与模组','上移','下移','加宽','显示','恢复默认','布局仅本次有效，浏览器存储不可用','返回首页']:['Dashboard layout','Saved for this account in this browser.','Network and host','Communication counters','Recent messages and modems','Move up','Move down','Wide','Show','Reset','Browser storage is unavailable','Home']

export const quietCopy=(locale:string)=>locale.startsWith('zh')?['本机免打扰','按这台设备的当地时间，静音网页来电与新短信提醒。仍可手动接听。','开始小时','结束小时','重要号码（每行一个，仅当前标签页保留）','开始和结束不能相同，时间范围为 0 至 23 时。']:['Quiet hours','Mute calls and message alerts in this browser using local time. Manual answering stays available.','From hour','To hour','Priority numbers (one per line, current tab only)','Choose two different hours from 0 to 23.']
export const legacyHint=(locale:string)=>locale.startsWith('zh')?['启用电话秘书与来电拦截','旧版服务草稿（不自动生效）','可在控制中心配置实际代接、来电黑名单和语音转写。为防止意外代接，旧版草稿不会被自动启用。']:['Voice assistant and call blocking','Legacy drafts (inactive)','Use Control center for active call rules and transcription. Legacy drafts stay inactive.']
