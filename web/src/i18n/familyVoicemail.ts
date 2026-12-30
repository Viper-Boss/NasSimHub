export function familyVoicemail(locale:string){
 return locale.startsWith('zh') ? {
  title:'家庭语音信箱', refresh:'刷新', empty:'暂无分配给你的留言', problem:'操作未完成，请刷新后核对线路授权和信箱配置。',
  unavailable:'这条留言已删除、过期或不再可访问。', listen:'收听', remove:'删除', confirm:'永久删除这条留言和音频？', expires:'到期',
  setup:'按 SIM 分配收件人', line:'来电线路', choose:'请选择', enable:'无人接听后，将新留言交给指定账号',
  owner:'收件人', days:'保留天数（1 至 30）', hint:'只列出有本线路权限的账号。更换收件人不转交历史留言，保留期限仅适用于新留言。关闭分配后恢复全局处理方式。',
  privacy:'仅收件人可在此收听和删除分配的留言。启用浏览器后台通知后可收到匿名提醒。分配的留言不进入管理员收件箱或第三方转写。',
  setupHint:'需在控制中心启用语音信箱并上传已告知录音的问候语。免打扰、仅手动接听和来电过滤规则优先。',
  ready:'已启用语音信箱并设置问候语', configure:'设置问候语与接听方式', saved:'已保存', save:'保存分配', noLine:'暂无可分配的线路',
  capacity:'每条线路最多 30 条，全机最多 120 条。达到容量限制时暂停自动接听，请先删除旧留言。'
 }:{
  title:'Family voicemail',refresh:'Refresh',empty:'No messages assigned to you',problem:'Unable to complete this action. Refresh and check line access and mailbox settings.',
  unavailable:'This message expired, was deleted or is no longer accessible.',listen:'Listen',remove:'Delete',confirm:'Permanently delete this message and its audio?',expires:'Expires',
  setup:'Assign a recipient per SIM',line:'Incoming line',choose:'Select',enable:'Send new unanswered messages to this account',
  owner:'Recipient',days:'Retention in days (1–30)',hint:'Only accounts with access to this line are shown. Changing the recipient or retention affects future messages only. Disable assignment to restore global handling.',
  privacy:'Only the assigned account can play or delete these messages. Enable browser push for private alerts. Assigned messages bypass the administrator inbox and external transcription.',
  setupHint:'Enable voicemail and upload a recording disclosure in Control Center. Do not disturb, manual pickup and caller filters take precedence.',
  ready:'Voicemail enabled and greeting set',configure:'Greeting and answering mode',saved:'Saved',save:'Save assignment',noLine:'No lines available',
  capacity:'Up to 30 messages per line and 120 per NAS. Automatic pickup pauses at capacity. Delete old messages to resume.'
 }
}
