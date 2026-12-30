import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

const cn = {
  title: '通信待办', open: '待处理', later: '稍后', done: '已完成',
  missed: '未接来电', message: '短信会话', failed: '投递失败', call: '通话提醒', all: '全部类型',
  callHint: '可以在已结束的通话详情中设置提醒。未接来电按原类型归类。',
  existing: '已有提醒，选择新时间会替换原提醒。', edit: '调整提醒',
  gone: '原记录已变更或暂时不可用，请重新打开再试。', inspectError: '暂时无法读取这条记录。',
  scheduledAt: '提醒时间', seeQueue: '查看待办', previousDone: '这项待办已完成。设置新提醒后将重新开启。',
  missedHint: '未读的未接来电自动加入。主动拒接和响铃中的电话不会自动加入。',
  failedHint: '仅含已收到失败回执的短信。请先核对原对话，系统不会自动重发。',
  messageHint: '按线路和对方号码合并未读短信。新到的短信会重新进入待处理。',
  personal: '仅你可见。完成待办不会把原记录标为已读，也不会触发转发。',
  how: '规则说明', lines: '按线路查看', allLines: '全部线路', noLine: '历史线路', unknown: '未知号码',
  search: '搜索联系人或号码', clear: '清除搜索', refresh: '刷新', loading: '正在读取待办…',
  empty: '当前没有待办', emptyHint: '有未读短信、未接来电或投递失败时会显示在这里。',
  noLater: '还没有稍后提醒', noDone: '还没有已完成的待办', noResults: '没有匹配的记录',
  reset: '清除筛选', error: '未能读取待办，请重试。', retry: '重试', demo: '演示模式未连接个人待办。',
  stale: '记录已变化，已重新读取。请核对后再操作。', saveError: '未能确认操作结果，请刷新核对。',
  detail: '查看通话', view: '查看短信', dial: '回拨', draft: '使用原线路打开拨号盘，确认后再拨出',
  unavailable: '原线路暂时不能回拨', schedule: '稍后提醒', defer: '稍后', complete: '完成',
  restore: '移回待处理', undo: '撤销完成', restored: '已移回待处理', completed: '已完成',
  scheduled: '已设提醒', due: '已到时间', reminder: '短信提醒', unread: '条未读', marked: '标为未读',
  selectPage: '选择本页', select: '选择', selected: '已选', cancel: '取消', choose: '批量处理',
  confirm: '设置提醒', custom: '自定义时间', invalid: '请选择未来 31 天内的时间。',
  help: '按本机时区显示。到期自动回到待处理。在控制中心启用浏览器后台通知后，关掉网页也能收到提醒，不含号码或正文。',
  min15: '15 分钟后', hour: '1 小时后', tomorrow: '明早 9 点',
  previous: '上一页', next: '下一页', total: (_count: number) => '项', clock: '更新于',
  notice: (_count: number) => '项待办已到提醒时间', jump: '去处理', close: '关闭', offline: '离线',
  note: '提醒会保留到处理或删除原记录。', waiting: '正在保存…'
}

const en: typeof cn = {
  title: 'Follow-ups', open: 'Open', later: 'Later', done: 'Done',
  missed: 'Missed calls', message: 'SMS chats', failed: 'Delivery failures', call: 'Call reminders', all: 'All types',
  callHint: 'Schedule a reminder from a finished call. Missed calls keep their original category.',
  existing: 'Choosing a new time replaces the existing reminder.', edit: 'Edit reminder',
  gone: 'This record changed or is unavailable. Reopen it and try again.', inspectError: 'Cannot read this record right now.',
  scheduledAt: 'Remind at', seeQueue: 'View follow-ups', previousDone: 'Already completed. A new reminder will reopen this item.',
  missedHint: 'Unread missed calls are added automatically. Rejected or ringing calls are excluded.',
  failedHint: 'Only confirmed failures are listed. Check the original conversation before resending. Nothing is retried automatically.',
  messageHint: 'Unread texts are grouped by line and sender. New texts create a new item.',
  personal: 'Only you see these changes. Completing an item never marks a record read or forwards it.',
  how: 'How it works', lines: 'By line', allLines: 'All lines', noLine: 'Past line', unknown: 'Unknown number',
  search: 'Find a contact or number', clear: 'Clear search', refresh: 'Refresh', loading: 'Loading follow-ups…',
  empty: 'All caught up', emptyHint: 'Unread chats, missed calls and delivery failures will appear here.',
  noLater: 'No reminders scheduled', noDone: 'No completed items', noResults: 'No matching records',
  reset: 'Clear filters', error: 'Could not load follow-ups. Please retry.', retry: 'Retry', demo: 'Personal follow-ups are unavailable in the demo.',
  stale: 'Records changed. Review the refreshed list and try again.', saveError: 'Update could not be confirmed. Refresh to check the result.',
  detail: 'View call', view: 'View SMS', dial: 'Call back', draft: 'Open the dialer on the original line. Confirm before calling.',
  unavailable: 'Original line unavailable for calls', schedule: 'Remind me later', defer: 'Later', complete: 'Done',
  restore: 'Reopen', undo: 'Undo', restored: 'Moved to Open', completed: 'Completed',
  scheduled: 'Reminder set', due: 'Due', reminder: 'Text reminder', unread: 'unread', marked: 'Marked unread',
  selectPage: 'Select page', select: 'Select', selected: 'Selected', cancel: 'Cancel', choose: 'Select',
  confirm: 'Schedule', custom: 'Local date and time', invalid: 'Choose a time within the next 31 days.',
  help: 'Times are local. Due items return to Open. Enable background notifications in Control Center for private reminders even when the page is closed.',
  min15: 'In 15 minutes', hour: 'In an hour', tomorrow: 'Tomorrow at 9',
  previous: 'Previous', next: 'Next', total: count => count === 1 ? 'item' : 'items', clock: 'Updated',
  notice: count => count === 1 ? 'reminder due' : 'reminders due', jump: 'Review', close: 'Dismiss', offline: 'Offline',
  note: 'Reminders remain until completed or the source is deleted.', waiting: 'Saving…'
}

export function useWords() {
  const { locale } = useI18n()
  return computed(() => locale.value.startsWith('zh') ? cn : en)
}
