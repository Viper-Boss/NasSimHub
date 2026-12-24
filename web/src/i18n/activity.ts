const zh = {
  all:'全部', ops:'运行与告警', calls:'通话', sms:'短信', updates:'升级', delivery:'转发',
  received:'收到短信', outbox:'发件记录', incoming:'来电', outgoing:'呼出', missed:'未接来电',
  refresh:'刷新记录', partial:'部分记录暂时不可用', empty:'暂无记录', more:'查看更多', unknown:'未知',
  note:'最近各 80 条通话和短信，不显示正文和对方号码。已读操作仅作用于运维通知。',
  queued:'等待发送', retry:'等待重试', sent:'已转发', sending:'发送中', expired:'已过期',
  failed:'失败', dropped:'已丢弃', cancelled:'已取消', line:'线路'
}
const en: typeof zh = {
  all:'All', ops:'Health & alerts', calls:'Calls', sms:'SMS', updates:'Updates', delivery:'Forwarding',
  received:'SMS received', outbox:'Outgoing SMS', incoming:'Incoming call', outgoing:'Outgoing call', missed:'Missed call',
  refresh:'Refresh activity', partial:'Some sources are unavailable', empty:'No events', more:'Show more', unknown:'Unknown',
  note:'Latest 80 calls and 80 messages. Text and peer numbers are omitted. Mark read only applies to system notices.',
  queued:'Queued', retry:'Retry pending', sent:'Forwarded', sending:'Sending', expired:'Expired',
  failed:'Failed', dropped:'Dropped', cancelled:'Cancelled', line:'Line'
}
export const activityLabels = (locale:string) => locale.startsWith('zh') ? zh : en
