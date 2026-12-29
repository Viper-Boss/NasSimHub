export function toolsCopy(locale: string) {
  return locale.startsWith('zh') ? {
    title: '整理与选卡', merge: '合并联系人', rules: '默认线路', transfer: '导入与导出 vCard',
    duplicatePhone: '重复号码只保留一份，使用主联系人的号码标签。',
    scan: '已检查全部联系人', found: '组疑似重复', empty: '没有同名或同号的联系人，也可手动选两位合并。',
    keep: '保留的联系人', remove: '并入后移除', choose: '请选择联系人', swap: '交换主次', line: '首选线路',
    warning: '合并后保留主联系人的姓名、主号码及现有头像，保留双方的号码、备注和收藏状态。另一条记录将删除，建议先备份。',
    lineConflict: '首选线路不同，将采用主联系人的线路。', avatarConflict: '头像不同，将采用主联系人的头像。',
    invalid: '请选择不同的联系人。合并后最多 50 个号码，备注不超过 4000 字。',
    failed: '未完成，请刷新后重试。若联系人关联了 nMobile，请保留关联的一方或先解除关联。',
    region: '号码初始归属与运营商仅供参考，携号转网后可能不同。', confirm: '确认合并', done: '已合并',
    more: '点击选择此组', help: '编辑联系人可设置首选线路。新拨号或新短信按最长前缀匹配，国际前缀以 + 开头，本地前缀按实际输入匹配。不同规则指向不同卡时需确认。回复和回拨优先保留原线路。',
    add: '添加前缀', prefix: '号码前缀', select: '选择线路', error: '最多 64 条，前缀需为 1 到 15 位数字，可带 +，不可重复。请检查线路。',
    changed: '保存失败，请刷新并重新核对规则和线路权限。', saved: '已保存当前账号的选卡规则', own: '仅当前账号', archived: '已失去授权', filter:'查找联系人或号码'
  } : {
    title:'Manage & route',merge:'Merge contacts',rules:'Line rules',transfer:'Import or export vCard',
    duplicatePhone:'Repeated numbers will be kept once with the primary contact’s labels.',
    scan:'All contacts checked',found:'possible duplicate groups',empty:'No duplicate names or numbers. You can still select two contacts manually.',
    keep:'Contact to keep',remove:'Remove after merging',choose:'Choose a contact',swap:'Swap contacts',line:'Preferred line',
    warning:'Keeps the primary name, main number and existing avatar. Combines numbers, notes and favorites. The other entry is deleted. Back up first.',
    lineConflict:'Different preferred lines. The primary contact wins.',avatarConflict:'Different avatars. The primary avatar wins.',
    invalid:'Choose distinct contacts, at most 50 numbers and 4,000 characters of notes.',
    failed:'Refresh and retry. Keep the contact linked to nMobile or unlink it first.',region:'Original number region and carrier may differ after porting.',
    confirm:'Confirm merge',done:'Merged',more:'Select this group',help:'Set the preferred line in the contact editor. New calls and texts use the longest prefix. Use + for international prefixes or local digits as entered. Conflicts require confirmation. Replies and callbacks retain their original line.',
    add:'Add prefix',prefix:'Number prefix',select:'Select line',error:'Up to 64 unique prefixes, 1–15 digits with optional +. Verify line access.',
    changed:'Save failed. Refresh and review rules and permissions.',saved:'Account preferences saved',own:'This account only',archived:'Access revoked',filter:'Find a contact or number'
  }
}

export function importReview(locale:string, total:number, matches:number, invalid:number) {
  return locale.startsWith('zh') ? {
    title:'核对 vCard 导入',
    message:`共 ${total} 条记录，其中 ${matches} 条匹配现有联系人，${invalid} 条有歧义或格式无效，将跳过。同号记录会合并，姓名、头像和备注可能更新。建议先导出备份。`,
    confirmLabel:'确认导入'
  } : {
    title:'Review vCard import',
    message:`${total} entries, ${matches} matching current contacts. ${invalid} ambiguous or invalid entries will be skipped. Matching numbers are combined. Names, pictures and notes may change. Export a backup first.`,
    confirmLabel:'Import'
  }
}

export function ruleCopy(locale: string) {
  return locale.startsWith('zh') ? {
    loading: '正在核对选卡规则', error: '规则读取失败，请重试或手动确认线路。',
    conflict: '选卡规则冲突，请核对当前线路。', different: '当前线路与规则不一致，请核对后继续。',
    contact: '联系人首选', prefix: '前缀 ', retry: '重试', confirm: '确认使用', confirmed: '已确认当前线路'
  } : {
    loading: 'Checking line rules', error: 'Rules unavailable. Retry or confirm this line.',
    conflict: 'Conflicting rules. Check this line.', different: 'Different line than the rule. Check before continuing.',
    contact: 'Contact', prefix: 'Prefix ', retry: 'Retry', confirm: 'Confirm', confirmed: 'Current line confirmed'
  }
}
