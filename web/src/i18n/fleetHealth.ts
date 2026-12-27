export const issues:Record<string,[string,string]>={
  line_pending:['管理在线，业务待确认','Management online, services pending'],modem_reset:['近期出现调制解调器复位','Recent modem reset'],ims_pending:['IMS 尚未确认','IMS not confirmed'],
  boot_fault:['启动检查异常','Boot check failed'],disk_risk:['存储异常','Storage at risk'],disk_warning:['存储预警','Storage warning'],
  slow_stop:['上次关机缓慢或未完成','Previous shutdown slow or incomplete'],recovery_paused:['自动恢复已退避','Recovery paused'],stale_link:['状态过期','Status stale'],
  sim_locked:['SIM 卡已锁定','SIM locked'], sim_absent:['未检测到 SIM 卡','SIM absent'],
  offline:['设备离线','Offline'], network:['未驻网','Not registered'], hot:['温度偏高','High temperature'],
  space:['应用空间不足','Low app space'], data:['数据分区不足','Low data space'],
  storage_error:['写入异常','Storage error'], sms:['短信同步重试中','Retrying SMS sync'], restart:['设备已重启','Restart detected']
}
const words = {
  peakSpan:['音量峰值 · 每格秒数','Peak level · seconds per bar'],
  peakHint:['从接通到结束。短线表示零，空白表示静音或无读数。','From connection to end. Short bars mean zero. Gaps indicate mute or unavailable readings.'],
  playbackBlocked:['浏览器暂停了播放，请检查自动播放权限。','Playback blocked. Check browser autoplay permission.'],
  inputStopped:['麦克风未运行，请检查输入设备。','Microphone inactive. Check the input device.'],
  receiveStalled:['连续未收到新音频包，远端静音或网络中断均有可能。','No new incoming packets. The sender may be silent or the link interrupted.'],
  sendStalled:['有麦克风输入但发送包数没有增加，请检查上行。','Microphone activity without new outbound packets. Check the uplink.'],
  receiveLoss:['接收端持续出现抖动或丢包，请检查下行网络。','Persistent jitter or packet loss on receive. Check the downlink.'],
  sendLoss:['对端连续报告抖动或丢包，请检查上行网络。','Remote endpoint repeatedly reported jitter or loss. Check the uplink.'],
  roundTrip:['多次往返延迟超过 300 毫秒。','Repeated round-trip delays above 300 ms.'],

  routeHistory:['连接配置历史','Connection history'],
  routeRestore:['恢复连接配置','Restore connections'],
  routeInfo:['验证原设备身份后恢复其连接路径。接管策略另行管理。','The original device must authenticate before restoring its transport paths. Policies are managed separately.'],
  inspect:['一键自检','Check all'],
  copy:['从其他设备复制策略','Copy policy from another device'],
  copyInfo:['只复制通话和短信接管开关。不会复制配对密钥、账号、地址或短信内容。','Copies call and SMS switches only. Credentials, addresses and message content stay on the original device.'],
  "linkEstimate": [
    "链路估分",
    "Link estimate"
  ],
  "exportAnonymousMetrics": [
    "导出脱敏指标",
    "Export anonymous metrics"
  ],
  "line": [
    "线路",
    "Line"
  ],
  "ringing": [
    "响铃",
    "Ringing"
  ],
  "busy": [
    "占用",
    "Busy"
  ],
  "signal": [
    "信号",
    "Signal"
  ],
  "freeSpace": [
    "应用可用",
    "Free space"
  ],
  "deviceAlert": [
    "设备提醒 · ",
    "Device alert · "
  ],
  "allOff": [
    "全部关闭",
    "All off"
  ],
  "restorePolicy": [
    "恢复接管策略 · ",
    "Restore policy · "
  ],
  "eachDeviceVerifiesTheSignature": [
    "逐台验证签名，收到两次新版本在线回报后继续。应用分区预留 32 MiB，最终空间检查由设备执行。",
    "Each device verifies the signature. Two fresh version reports are required before continuing. Devices enforce the 32 MiB reserve."
  ],
  "selectVisibleIdleDevices": [
    "选择筛选后的空闲设备",
    "Select visible idle devices"
  ],
  "showingLastKnownStateRefresh": [
    "状态刷新失败，当前为上次读数。请刷新后再升级。",
    "Showing last known state. Refresh before upgrading."
  ],
  "alerts": [
    "需关注",
    "Alerts"
  ],
  "searchDevices": [
    "搜索设备",
    "Search devices"
  ],
  "ipCarrierVersionId": [
    "IP、运营商、版本、设备 ID",
    "IP, carrier, version, ID"
  ],
  "filter": [
    "筛选",
    "Filter"
  ],
  "all": [
    "全部",
    "All"
  ],
  "sort": [
    "排序",
    "Sort"
  ],
  "callsFirst": [
    "通话优先",
    "Calls first"
  ],
  "cards": [
    "展开卡片",
    "Cards"
  ],
  "compact": [
    "紧凑列表",
    "Compact"
  ],
  "noMatchingDevices": [
    "没有符合条件的设备",
    "No matching devices"
  ],
  "lineHealthTrends": [
    "线路自检与趋势",
    "Line health & trends"
  ],
  "appFree": [
    "应用可用",
    "App free"
  ],
  "unverified": [
    "未核实",
    "unverified"
  ],
  "smsPending": [
    "短信待确认",
    "SMS pending"
  ],
  "imsShowsARecentLine": [
    "IMS 为有效期内的线路检查结果。无线制式和 PCM 采样率不能证明通话承载。",
    "IMS shows a recent line check. Radio type and PCM rate do not establish the call bearer."
  ],
  "routeChanges": [
    "链路切换",
    "Route changes"
  ],
  "restarts": [
    "重启",
    "Restarts"
  ],
  "dataFree": [
    "数据可用",
    "Data free"
  ],
  "metric": [
    "历史指标",
    "Metric"
  ],
  "upTo120SamplesGaps": [
    "最近 120 次采样，空白表示无读数。换卡或 NAS 服务重启后重新采集。",
    "Up to 120 samples. Gaps mean unknown. Resets on SIM change or service restart."
  ],
  "policyHistory": [
    "接管策略历史",
    "Policy history"
  ],
  "restore": [
    "恢复策略",
    "Restore"
  ]
} as const
export function fleetWord(language:string,key:keyof typeof words){
  return words[key][language.startsWith('zh')?0:1]
}
