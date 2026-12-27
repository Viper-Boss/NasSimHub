const warnings = {
  disabled: ['规则未启用', 'Disabled'],
  line: ['线路不同', 'Different line'],
  sender: ['发送方不同', 'Different sender'],
  category: ['类别不同', 'Different category'],
  keyword: ['未找到关键词', 'Keyword not found'],
  match: ['首先命中', 'First match'],
  shadowed: ['也命中，前一条规则已决定处理方式', 'Also matches, superseded by the first match'],
  repeated: ['同一目标，不会重复执行此规则', 'Same destination, this rule will not run twice'],
  risk: [
    '多个通道指向同一目的地，可能重复提醒。',
    'Several channels resolve to the same destination. Notifications may repeat.',
  ],
  nas: ['当前允许 NAS 处理', 'NAS processing enabled'],
  node_gated: [
    '此线路未允许 NAS 转发，NAS 将跳过。请在棒子上查看转发策略。',
    'NAS forwarding not granted for this line. Check policy on the stick.',
  ],
  unknown: ['未核实线路状态，仅预览规则。', 'Line state unavailable. Rules only.'],
  unspecified: ['未指定线路，仅预览规则。', 'No line selected. Rules only.'],
  paused: ['线路已暂停或正在静默，NAS 将跳过。', 'The line is paused or quiet. NAS will skip it.'],
  conditions: [
    '按顺序执行首条命中规则。预演不会发送、加入队列或更改配置。验证码授权和外部服务结果需在实际转发时确认。',
    'Only the first match runs. No delivery, queue change or configuration write. Code permissions and provider outcomes are checked at dispatch.',
  ],
} as const
export const traceHint = (locale: string, key: string) =>
  Object.hasOwn(warnings, key)
    ? warnings[key as keyof typeof warnings][locale.startsWith('zh') ? 0 : 1]
    : ''
