const zh = {
  probe: '检测配对连接',
  lastRoute:'最近一次传输', switched:'切换时间', roundTrip:'请求往返',
  carriers: { nkn:'NKN 加密中继', peer:'配对 NAS 中继', direct:'直连', unreachable:'不可达' } as Record<string,string>,
  switches: {lan:'优先使用局域网', direct:'直连可用', waiting:'暂时不可达，等待恢复', recovered:'已恢复直连', direct_unavailable:'直连未建立或无应答', relay_unavailable:'直连与 NKN 均不可用'} as Record<string,string>,
  title: 'NAS 直连',
  intro: '和另一台 NasSimHub 互相转交新短信和未接来电。两台 NAS 通过公共 BT 网络找到对方，数据加密后直接传送，不需要公网 IP 或中间服务器。',
  enable: '开启 NAS 直连', enableHint: '关闭时不占用端口，也不联网。',
  name: '本机名称', nameHint: '只告诉已配对的 NAS。',
  port: 'UDP 端口', portHint: '一般不用改。路由器上转发这个 UDP 端口，可以提高连通率。',
  relay: '允许帮已配对的 NAS 转交', relayHint: '另外两台 NAS 连不上对方、但都和本机相连时，由本机转交。本机看不到内容。',
  save: '保存', saving: '正在保存…', saved: '已保存',
  network: '网络情况', restarting: '端口暂时打不开，会自动重试：{error}',
  dht: { unknown: '正在连接公共 BT 网络', ok: '已连上公共 BT 网络', unreachable: '连不上公共 BT 网络' },
  nat: {
    unknown: '正在判断网络类型', open: '公网可直达',
    stable: '家用路由器，通常可以直连', changing: '端口每次都变，只能连到公网可直达的 NAS'
  },
  ipv6: '有公网 IPv6', noIPv6: '没有公网 IPv6', nkn: 'NKN 备用通道可用', noNKN: 'NKN 备用通道未连接', portNow: 'UDP {port}',
  pairTitle: '配对', pairHint: '在一台 NAS 上生成配对码，在另一台输入。配对码 10 分钟内有效，只能用一次。',
  create: '生成配对码', codeInput: '输入对方的配对码', join: '配对', cancel: '取消', copy: '复制', copied: '已复制',
  pairCode: '在另一台 NAS 上输入', pairLeft: '还剩 {minutes} 分钟',
  pairWaiting: '正在通过公共 BT 网络找对方，通常需要一两分钟。',
  pairNoDHT: '暂时连不上公共 BT 网络，正在重试。请检查 NAS 能否访问外网。',
  pairDone: '配对完成。请核对两台 NAS 上的核对码是否一样。',
  pairFailed: {
    expired: '时间到了，没有找到对方。请重新生成配对码。', self: '这是本机自己生成的配对码，请在另一台 NAS 上输入。',
    storage: '配对信息没有存下来，请重试。', no_socket: '端口打不开，无法配对。', no_dht: '一直连不上公共 BT 网络，没有配对成功。'
  } as Record<string, string>,
  peers: '已配对的 NAS', none: '还没有配对。', check: '核对码 {code}',
  states: { connected: '已直连', searching: '正在查找', punching: '正在连接', waiting: '未连接', off: '未运行' },
  paths: { lan: '同一局域网', ipv6: 'IPv6 直连', ipv4: 'IPv4 直连' } as Record<string, string>,
  relayed: '没有直连，经备用通道加密转交',
  reasons: {
    no_dht: '连不上公共 BT 网络，稍后自动重试。', not_found: '没有找到对方，可能不在线或未开启。稍后自动重试。',
    nat: '两边的路由器都不允许直连。任意一边开通 IPv6，或在路由器上转发 UDP 端口，就能连上。',
    no_path: '找到了对方，但没有打通，稍后自动重试。'
  } as Record<string, string>,
  ended: '对方已解除配对。', queued: '{count} 条等待发送，最多保留 7 天。', seen: '上次连接 {time}',
  share: '转交给对方', shareSMS: '新短信', shareCalls: '未接来电', lines: '哪些线路', noLines: '还没有线路。',
  shareHint: '默认不转交。对方的管理员能看到号码和内容，包括验证码。设备的“转发”开关和验证码外发限制仍然有效。',
  peerName: '备注名', remove: '解除配对', removeText: '解除后不再互相转交，等待发送的内容会丢弃。已收到的记录保留。',
  inbox: '对方转交来的消息', inboxNone: '还没有收到。', unread: '{count} 条未读', markRead: '全部标为已读',
  deleteOne: '删除', clear: '全部删除', clearText: '删除全部转交来的消息？对方 NAS 上的原消息不受影响。',
  missed: '未接来电', unknown: '未知号码',
  loading: '正在读取…', retry: '重试', failed: '操作未完成：{error}', demo: '演示模式，没有保存。'
}
const en: typeof zh = {
  probe: 'Check paired route',
  lastRoute:'Last transfer', switched:'Switched', roundTrip:'Request round trip',
  carriers: { nkn:'Encrypted NKN relay', peer:'Paired NAS relay', direct:'Direct', unreachable:'Unreachable' },
  switches: {lan:'Local network preferred', direct:'Direct available', waiting:'Unreachable, waiting to recover', recovered:'Direct connection restored', direct_unavailable:'Direct unavailable or unanswered', relay_unavailable:'Direct and NKN unavailable'},
  title: 'NAS direct link',
  intro: 'Pass new messages and missed calls to another NasSimHub. The two find each other on the public BitTorrent network and send encrypted data directly, with no public IP or server in between.',
  enable: 'Turn on the direct link', enableHint: 'While off, it opens no port and makes no connection.',
  name: 'Name of this NAS', nameHint: 'Only paired NAS see it.',
  port: 'UDP port', portHint: 'Rarely needs changing. Forwarding this UDP port on your router makes connecting easier.',
  relay: 'Pass messages between paired NAS', relayHint: 'When two others cannot reach each other but both reach this one. This NAS cannot read them.',
  save: 'Save', saving: 'Saving…', saved: 'Saved',
  network: 'Network', restarting: 'The port cannot be opened yet and is retried: {error}',
  dht: { unknown: 'Joining the BitTorrent network', ok: 'On the BitTorrent network', unreachable: 'BitTorrent network unreachable' },
  nat: {
    unknown: 'Checking the network type', open: 'Reachable from the internet',
    stable: 'Home router, direct links usually work', changing: 'Port keeps changing, reaches only NAS open to the internet'
  },
  ipv6: 'Public IPv6', noIPv6: 'No public IPv6', nkn: 'NKN fallback ready', noNKN: 'NKN fallback not connected', portNow: 'UDP {port}',
  pairTitle: 'Pair', pairHint: 'Create a code on one NAS and enter it on the other. It lasts 10 minutes and works once.',
  create: 'Create a code', codeInput: "The other NAS's code", join: 'Pair', cancel: 'Cancel', copy: 'Copy', copied: 'Copied',
  pairCode: 'Enter this on the other NAS', pairLeft: '{minutes} min left',
  pairWaiting: 'Looking for the other NAS on the BitTorrent network. This usually takes a minute or two.',
  pairNoDHT: 'The BitTorrent network is unreachable and is retried. Check that the NAS can reach the internet.',
  pairDone: 'Paired. Make sure both NAS show the same check code.',
  pairFailed: {
    expired: 'Time ran out before the other NAS was found. Create a new code.', self: 'This NAS created that code. Enter it on the other one.',
    storage: 'The pairing could not be stored. Try again.', no_socket: 'The port cannot be opened, so pairing is impossible.',
    no_dht: 'The BitTorrent network stayed unreachable, so pairing did not succeed.'
  },
  peers: 'Paired NAS', none: 'Nothing paired yet.', check: 'Check code {code}',
  states: { connected: 'Connected', searching: 'Searching', punching: 'Connecting', waiting: 'Not connected', off: 'Not running' },
  paths: { lan: 'Same local network', ipv6: 'Direct over IPv6', ipv4: 'Direct over IPv4' },
  relayed: 'No direct link. Messages take an encrypted fallback.',
  reasons: {
    no_dht: 'The BitTorrent network is unreachable. Retried automatically.', not_found: 'Not found. It may be offline or turned off. Retried automatically.',
    nat: 'Neither router allows a direct link. IPv6 on either side, or forwarding the UDP port on either router, fixes this.',
    no_path: 'Found, but no way through yet. Retried automatically.'
  },
  ended: 'The other NAS ended this pairing.', queued: '{count} waiting to be sent, kept for up to 7 days.', seen: 'Last connected {time}',
  share: 'Pass to the other NAS', shareSMS: 'New messages', shareCalls: 'Missed calls', lines: 'From these lines', noLines: 'No lines yet.',
  shareHint: 'Off by default. Administrators there see numbers and content, including verification codes. Each device\'s forwarding switch and code limits still apply.',
  peerName: 'Name', remove: 'Unpair', removeText: 'Nothing more is exchanged and waiting items are dropped. Messages already received stay.',
  inbox: 'Received from other NAS', inboxNone: 'Nothing received yet.', unread: '{count} unread', markRead: 'Mark all read',
  deleteOne: 'Delete', clear: 'Delete all', clearText: 'Delete everything received here? The originals on the other NAS stay.',
  missed: 'Missed call', unknown: 'Unknown number',
  loading: 'Loading…', retry: 'Retry', failed: 'Not completed: {error}', demo: 'Demo mode: nothing was saved.'
}
export const directLabels = (locale: string) => locale.startsWith('zh') ? zh : en
export const fill = (text: string, values: Record<string, string | number>) =>
  text.replace(/\{(\w+)\}/g, (_, key: string) => String(values[key] ?? ''))
