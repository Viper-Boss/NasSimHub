export const statuses: Record<string,string> = {failed:'失败',unknown:'待核实',confirmed:'已确认',rollback:'已回退',interrupted:'已中断',success:'成功',ok:'已恢复',warning:'需关注',running:'运行中',cancelled:'已取消',observed:'新版已运行'}

export function dailyCopy(zh:boolean) {
  const labels = zh ?
  {contact:'联系人',sms:'短信',call:'通话',recording:'录音转录',chat:'聊天',device:'设备',offline:'离线',system:'系统',upgrade:'升级',missed:'未接来电',voicemail:'语音留言',report:'通信日报'} :
  {contact:'Contacts',sms:'SMS',call:'Calls',recording:'Transcripts',chat:'Chat',device:'Devices',offline:'Offline',system:'System',upgrade:'Updates',missed:'Missed calls',voicemail:'Voicemail',report:'Daily report'}
  return { labels,
    assistant: zh ? 'AI 助理与日报' : 'AI and daily report',
    title: zh ? '通知中心' : 'Notifications',
    placeholder: zh ? '搜索联系人、短信正文、通话、设备…' : 'Search contacts, SMS, calls, devices…',
    type: zh ? '通知类型' : 'Type',
    all: zh ? '全部类型' : 'All types',
    unread: zh ? '未读' : 'Unread',
    mark: zh ? '本页已读' : 'Mark page read',
    hint: zh ? '可按姓名、号码或关键词查找历史记录。' : 'Find records by name, number or keyword.',
    extra: zh ? '同时搜索已保存的录音转录和 nMobile 聊天。' : 'Also searches saved transcripts and nMobile chats.',
    error: zh ? '读取失败，请检查连接' : 'Unable to load data',
    retry: zh ? '重试' : 'Retry',
    loading: zh ? '正在读取…' : 'Loading…',
    empty: zh ? '暂无符合条件的通知' : 'No matching notifications',
    readHint: zh ? '本页已读只清除当前账号的通知红点。打开原记录时，按短信或通话页的规则更新已读。' : 'Mark page read only clears your notification dots. Opening a message or call uses its own read rules.',
    missing: zh ? '近期记录暂不可用' : 'Recent activity unavailable',
    none: zh ? '暂无通信记录' : 'No recent activity',
    sms: zh ? '短信' : 'SMS',
    call: zh ? '通话' : 'Call',
    unknown: zh ? '语音未核验' : 'Voice unverified',
    unsupported: zh ? '不支持语音' : 'No voice support',
    ready: zh ? '语音可用' : 'Voice ready',
  }
}
