const dictionary={
 title:['短信中心','Message center'], tools:['短信工具','SMS tools'], sub:['在 NAS 上整理当前账号可见的短信','Organize messages available to this account on the NAS'],
 inbox:['已筛选','Inbox'],all:['全部短信','All SMS'],facts:['待办提取','Highlights'],vault:['验证码箱','Code vault'],junk:['垃圾短信','Junk'],archive:['归档库','Archive'],
 lookup:['全文搜索，可用空格组合关键词','Search every message, separate words with spaces'],go:['搜索','Search'],clear:['清空条件','Reset'],filter:['筛选','Filters'],any:['全部','All'],line:['SIM 线路','SIM line'],sender:['对方号码','Other number'],kind:['短信分类','Topic'],purpose:['验证码用途','Code type'],from:['起始日期','From date'],to:['结束日期','Through date'],min:['最低金额（元）','Minimum CNY'],max:['最高金额（元）','Maximum CNY'],
 login:['登录','Login'],register:['注册与绑定','Registration'],payment:['交易支付','Payment'],reset:['密码重置','Password reset'],other:['其他验证','Other code'],
 bank:['银行','Banking'],bill:['账单','Bills'],courier:['物流','Delivery'],carrier:['运营商','Carrier'],code:['验证码','Verification'],travel:['出行','Travel'],purchase:['消费','Purchases'],security:['安全提醒','Security'],promo:['营销','Promotion'],normal:['普通','Other'],
 pickup:['取件码','Pickup code'],train:['车次','Train'],flight:['航班','Flight'],payment_due:['缴费日期','Payment due'],repay_due:['还款日','Repayment due'],
 clean:['自动从验证码箱移除已过期项','Automatically hide expired entries from the vault'],expired:['已过期','Expired'],copied:['已复制并隐藏','Copied and hidden'],reveal:['重新显示','Reveal'],copy:['复制','Copy'],estimated:['估算','Estimated'],
 vaultHint:['按短信签名或号码分组。未注明时限按 5 分钟估算，实际期限以服务方为准。清理仅影响验证码箱，原短信保留。','Grouped by claimed signature or sender. Codes default to 5 minutes when unspecified. The issuer decides validity. Cleanup leaves original SMS intact.'],
 factsHint:['根据文字提取，日期按原文显示。请在办理前核对原短信。','Text hints only. Dates are shown as written. Check the original before acting.'],
 archiveHint:['仅本人可查的加密副本。原短信和转发不变。可导入本应用导出的 JSON 或 CSV，相同线路、对方、方向、时间和内容只保留一份。','Private encrypted copies. Original inbox and forwarding stay unchanged. Restore this app’s JSON or CSV. Line, peer, direction, time and content identify duplicates.'],
 junkHint:['本地分类仅影响本账号的短信中心。不会删除原短信或更改棒子的转发。','Personal classification in the message center. It never deletes originals or changes stick forwarding.'],
 inboxHint:['排除了垃圾短信。查看原文请打开会话。','Excludes junk. Open a conversation for original messages.'],
 rules:['分类规则','Rules'],allow:['白名单','Allow list'],block:['黑名单','Block list'],keywords:['垃圾关键词','Junk keywords'],promotions:['将营销短信归为垃圾短信','Classify promotions as junk'],rulesHint:['每行一项，名单填写完整号码。手动标记优先，其次为白名单、黑名单。验证码和安全提醒不按关键词或营销规则归入垃圾。','One per line. Use full numbers. Manual decisions take priority, then allowed and blocked senders. Marketing and keyword rules skip security alerts and codes.'],
 save:['保存规则','Save rules'],saved:['规则已更新','Rules updated'],keyword:['关键词命中','Keyword'],promotion:['营销规则','Promotion rule'],priority:['重要提醒','Priority'],restored:['已恢复','Restored'],manual:['手动标记','Manual'],
 similar:['合并相似内容','Group similar'],more:['继续查找','Find more'],count:['条结果','results'],busy:['正在处理','Working'],empty:['没有匹配的短信','No matching messages'],scanned:['已检查','Scanned'],unit:['条','messages'],incomplete:['仍有未加载的历史记录','More history is available'],allDone:['已查完','Search complete'],retry:['重试','Retry'],
 archiveRows:['归档选中项','Archive selection'],archiveAll:['归档筛选结果','Archive results'],purge:['删除所选副本','Delete copies'],removeHint:['将永久删除当前选中的私人归档副本。原短信不受影响。','Delete selected private copies permanently. Originals remain unchanged.'],
 open:['查看原文','Open message'],tag:['移入垃圾','Mark junk'],restore:['恢复','Keep'],auto:['按规则分类','Use rules'],incoming:['收到','Received'],outgoing:['发出','Sent'],export:['导出','Export'],import:['导入副本','Restore copies'],choose:['选择短信','Select'],select:['全选已加载','Select loaded'],none:['取消选择','Deselect'],cancel:['取消','Cancel'],close:['关闭','Close'],download:['确认下载','Download'],formats:['导出格式','Format'],
 scope:['按已提交的筛选条件处理所有结果，不限当前页。存在选中项时仅处理选中项。','Includes all results of the applied filters, across pages. A selection limits the action to those messages.'],
 privacy:['导出文件为明文，可能含有验证码和个人信息。请妥善保存。','Exports are plain text and may contain verification codes and personal information. Store them privately.'],
 importHint:['导入为只读副本，不会重新收发、转发或写入验证码箱。','Import as read-only copies. No sending, forwarding or code vault entries.'],
 invalid:['请检查日期和金额范围。','Check the date and amount ranges.'],fail:['处理未完成，请检查线路权限和服务器状态后重试。','Could not finish. Check permissions and server status and retry.'],copyFailure:['无法访问剪贴板，请手动复制。','Clipboard unavailable. Copy manually.'],badFile:['请使用本应用导出的 JSON 或 CSV，并检查所含线路权限。','Use an export from this app in JSON or CSV format and verify line access.'],
 tooLarge:['请缩小时间范围。单次最多 25,000 条或 32 MiB。','Narrow the time range. At most 25,000 messages or 32 MiB per operation.'],done:['已完成','Completed'],dupes:['跳过重复','Duplicates skipped'],partial:['部分批次已完成，可重新执行自动去重。','Some batches completed. Retrying is safe.'],unknown:['未匹配线路','Unknown line'],copiedOk:['已复制','Copied'],offline:['无法读取，请刷新重试','Unavailable, please retry'],
 pending:['条件已变更，请先搜索。','Filters changed. Search to apply.'],asRead:['保持原短信','Original kept'],showAll:['展开全部','Expand'],collapse:['收起','Collapse']
} as const
export type LibraryKey=keyof typeof dictionary
export const libraryText=(locale:string,key:LibraryKey)=>dictionary[key]?.[locale.startsWith('zh')?0:1]??key
