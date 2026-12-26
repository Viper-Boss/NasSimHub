export function radioLabels(zh: boolean) {
  return zh ? {
    snapshot: '设备快照', ims: '上次 IMS 检测', refresh: '刷新读数', previous: '上次信号',
    registered: '已驻网', undated: '无快照时间', unconfirmed: '驻网未确认', mismatch: '等待当前线路数据',
    interrupted: '采集已中断', stale: '快照超过 2 分钟', clock: '设备时间异常',
    radioOff: '蜂窝无线已关闭', flight: '飞行模式', emergency: '仅紧急呼叫', denied: '网络拒绝注册',
    searching: '正在搜网', noService: '未驻网', missing: '未上报信号强度',
    no_imsa: '设备未提供 IMS 接口', error: '检测异常', registering: '注册中', checking: '检测中', unavailable: '已注册，语音待确认',
    imsStale: '检测已过期（超过 24 小时）', unknown: '暂无有效读数', volte: 'VoLTE', vowifi: 'VoWiFi',
    unregistered: 'IMS 未注册'
  } : {
    snapshot: 'Device snapshot', ims: 'Last IMS check', refresh: 'Refresh readings', previous: 'Last signal',
    registered: 'Registered', undated: 'No snapshot time', unconfirmed: 'Registration unconfirmed', mismatch: 'Waiting for this line',
    interrupted: 'Collection interrupted', stale: 'Snapshot over 2 minutes old', clock: 'Clock mismatch',
    radioOff: 'Cellular radio off', flight: 'Airplane mode', emergency: 'Emergency only', denied: 'Registration denied',
    searching: 'Searching for network', noService: 'No service', missing: 'Signal not reported',
    no_imsa: 'IMS interface unavailable', error: 'Check failed', registering: 'Registering', checking: 'Checking', unavailable: 'Registered, voice unconfirmed',
    imsStale: 'Check expired (over 24 hours)', unknown: 'No valid reading', volte: 'VoLTE', vowifi: 'VoWiFi',
    unregistered: 'IMS unregistered'
  }
}
