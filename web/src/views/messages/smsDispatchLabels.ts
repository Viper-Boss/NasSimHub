const zh = {
  invalid: '请输入一个电话号码或短信服务短号。',
  changed: '此线路的 SIM 信息已变化。请核对号码和当前 SIM 后再发送。',
  accept: '使用当前 SIM',
  pending: '正在等待这条短信的提交结果，请勿重复发送。',
  uncertain: '未能确认这条短信是否已提交。请先核对原会话，系统不会自动重发。',
  check: '核对原会话',
  checking: '正在读取原会话…',
  failed: '无法读取原会话，请检查连接和权限。',
  none: '近期记录中未找到相同的发件，仍有可能已发出。',
  match: '最近一条相同的发件',
  exact: '已查到本次请求的发件记录',
  caution: '相同内容不一定是本次发送。',
  retry: '按原请求重试',
  release: '结束核对',
  releaseTitle: '结束核对并保留草稿？',
  releaseBody: '此操作不会发送短信。之后再发送会创建新请求，可能导致重复发送。',
  retryTitle: '按原请求重试？',
  retryBody: '如果网关没有收到上次请求，这次会提交短信。请核对收件人和 SIM。'
}

const en: typeof zh = {
  invalid: 'Enter one phone number or SMS short code.',
  changed: 'The SIM details changed. Check the number and the current SIM before sending.',
  accept: 'Use current SIM',
  pending: 'Waiting for confirmation. Please do not send this message again.',
  uncertain: 'Submission was not confirmed. Check the original conversation first. No automatic retry.',
  check: 'Check original conversation',
  checking: 'Checking the original conversation…',
  failed: 'Cannot read this conversation. Check your connection and permissions.',
  none: 'No recent matching outgoing message. It may still have been sent.',
  match: 'Latest matching outgoing message',
  exact: 'Found the outgoing record for this request',
  caution: 'This may be an earlier message with the same text.',
  retry: 'Retry original request',
  release: 'Finish review',
  releaseTitle: 'Finish review and keep the draft?',
  releaseBody: 'This does not send a message. Sending later starts a new request and could cause a duplicate.',
  retryTitle: 'Retry the original request?',
  retryBody: 'If the gateway missed the first request, it will submit this message now. Check the recipient and SIM.'
}

export const smsDispatchLabels = (locale: string) => locale.startsWith('zh') ? zh : en
