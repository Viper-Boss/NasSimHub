export const labels:Record<string,[string,string]>={
  login:['登录','Login'], member_update:['成员权限或资料','Account or permissions'],session_revoke:['撤销会话','Session revocation'],
  password_change:['修改密码','Password change'], management:['管理操作','Management'], sms:['短信操作','SMS'],
  recording:['录音操作','Recording'],recording_read:['下载录音','Recording access'],call:['通话操作','Call']
}

export const auditCopy = (zh: boolean) => ({
  unknown: zh ? '未知账号' : 'Unknown account',
  confirm: zh ? '退出此成员的所有网页会话并撤销移动端配对？' : 'Sign this member out everywhere and revoke mobile pairing?',
  title: zh ? '活跃会话与安全审计' : 'Active sessions & audit',
  demo: zh ? '演示模式不读取或撤销真实会话。' : 'Sessions are unavailable in demo mode.',
  error: zh ? '操作未确认，请重新读取。' : 'Could not confirm the result. Refresh to check.',
  refresh: zh ? '刷新' : 'Refresh',
  current: zh ? '当前账号' : 'Selected account',
  paired: zh ? '已配对' : 'Paired',
  pending: zh ? '待配对' : 'Pairing pending',
  active: zh ? '网页最近活动' : 'Last web activity',
  revoke: zh ? '撤销此成员的全部会话和配对' : 'Revoke all sessions & pairings for this member',
  events: zh ? '全网关操作记录（最近 100 条）' : 'Gateway activity (latest 100)',
})

export const grantNames = (zh: boolean) => zh?['短信','通话','录音与留言','线路管理']:['SMS','Calls','Recordings & voicemail','Line management']
export const grantHint = (zh: boolean) => zh ? '新增线路默认只开放短信。线路管理仅涵盖成员可用的线路设置，全局管理仍归管理员。' : 'New assignments start with SMS only. Line management excludes administrator settings.'
