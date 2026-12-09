export function rustSimHubUSBCopy(locale: string) {
  return locale.startsWith('zh') ? {
    title: 'USB 模组', online: 'USB 模组在线', offline: 'USB 模组离线', checking: 'USB 状态待确认',
    capacity: '设备容量', link: '查看 USB 绑定',
    states: { available: '可绑定', bound: '已绑定 · USB 在线', owned_elsewhere: '已绑定另一台 NasSimHub', offline: '已记录 · USB 离线', unverified: '等待验证' },
    lines: { ready: 'SIM 就绪', absent: '未插 SIM', locked: 'SIM 已锁定', observing: '正在读取 SIM', unavailable: '暂时读不到 SIM' },
  } : {
    title: 'USB modules', online: 'USB module online', offline: 'USB module offline', checking: 'USB status unconfirmed',
    capacity: 'Device capacity', link: 'View USB bindings',
    states: { available: 'Ready to bind', bound: 'Bound · USB online', owned_elsewhere: 'Bound to another NasSimHub', offline: 'Saved · USB offline', unverified: 'Awaiting verification' },
    lines: { ready: 'SIM ready', absent: 'No SIM', locked: 'SIM locked', observing: 'Reading SIM', unavailable: 'SIM unavailable' },
  }
}
