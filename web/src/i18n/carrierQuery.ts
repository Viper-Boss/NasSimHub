const zh: Record<string, string> = {
  'Scheduled carrier SMS': '运营商定时查询',
  'Paused': '已暂停',
  'Enabled': '已启用',
  'Off': '未启用',
  'Refresh': '刷新',
  'Settings changed or unavailable. Refresh and check the SIM.': '设置已变化或不可用，请刷新并核对 SIM。',
  'Query': '查询项目',
  'Balance': '话费余额',
  'Allowance or data': '套餐或流量余量',
  'Interval': '查询间隔',
  'Every 7 days': '每 7 天',
  'Daily': '每天',
  'One SMS per interval between 09:00 and 20:00 gateway time. Charges may apply. Regional commands vary. Only explicit balances and remaining data or minutes are parsed.': '网关当地时间 09:00–20:00 内，每个周期自动发送一条短信，可能收费。运营商指令因地区而异，仅解析回复中明确的余额、剩余流量和通话分钟数。',
  'Check registration, SIM, carrier and SMS permissions. No queries while roaming or unidentified.': '请检查驻网、SIM 身份、运营商及短信发送权限。漫游或无法识别时不发送。',
  'Last attempt': '上次尝试',
  'Submitted. Check the reply.': '已提交，请核对回信',
  'Unconfirmed. Check sent messages before re-enabling.': '结果不确定，已暂停。请核对已发记录后再启用。',
  'Acknowledged': '已核对',
  'Check gateway automation, the current SIM and recent submissions.': '请检查网关自动化开关，并确认当前 SIM 和发送记录。',
  'Confirm scheduled SMS': '确认并启用定时短信',
  'Disable queries': '停用查询'
}

export function carrierText(locale: string, english: string) {
  return locale.startsWith('zh') ? zh[english] || english : english
}
