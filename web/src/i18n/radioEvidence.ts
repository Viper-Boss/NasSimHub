export const labels:Record<string,[string,string]> = {
  management:['管理连接','Control'],sim:['SIM 就绪','SIM ready'],network:['驻网','Registration'],sms:['短信','SMS'],voice:['通话','Calls'],ims:['IMS 注册','IMS registered'],
  ready:['就绪','Ready'],registered:['已注册','Registered'],searching:['搜网中','Searching'],disabled:['已关闭','Disabled'],send:['仅发送','Send only'],receive:['仅接收','Receive only'],
  locked:['已锁定','Locked'],observing:['识别中','Identifying'],absent:['未插卡','Absent'],unavailable:['未就绪','Unavailable'],degraded:['异常','Degraded'],checking:['核验中','Checking'],unknown:['待确认','Unknown'],waiting:['等待中','Waiting'],
  unregistered:['未注册','Unregistered'],no_imsa:['接口不可用','No IMS interface'],registering:['注册中','Registering'],error:['查询异常','Query error'],volte:['VoLTE','VoLTE'],vowifi:['VoWiFi','VoWiFi'],
  before:['变化前','Before change'],status:['查询状态','Status'],catalogue:['通话列表','Call list'],lease:['通话租约','Call lease'],fence:['复核线路','Line check'],registration:['核对驻网','Network check'],snapshot:['状态采样','Snapshot'],
  boot:['系统启动','Boot'],wifi:['Wi-Fi 关联','Wi-Fi associated'],modem:['调制解调器启动','Modem started'],reset:['调制解调器复位','Modem reset'],recovered:['处理器恢复','Processor up'],
  intentional:['固件主动复位','Intentional reset'],watchdog:['看门狗','Watchdog'],fatal:['内部故障','Fatal fault'],weak:['弱信号','Weak signal'],hot:['高温','Overheating'],disk:['存储','Storage'],link:['近一小时连接中断','Link failures in 1h'],
}
export const translations = {
  "Could not verify services. Check": "当前未能确认业务状态，请检查",
  "Waiting for registration to verify IMS.": "等待稳定驻网再核验 IMS。",
  "Observed call bearer": "当前通话实测承载",
  "IMS voice service observed. Verify the bearer during a call.": "已观察到 IMS 语音服务，实际通话承载需在接通后核验。",
  "IMS interface missing. Voice registration is unknown.": "设备未提供 IMS 查询接口，暂时无法核验语音注册。",
  "Roaming. Verify the carriers’ VoLTE roaming agreement.": "漫游中，IMS 尚未注册。请核对漫游地与归属地的 VoLTE 协议。",
  "Check voice provisioning and coverage.": "IMS 尚未注册。请核对高清通话业务、信号和当地网络支持。",
  "IMS registered. Voice service or bearer is unconfirmed.": "IMS 已注册，仍缺少语音服务或承载证据。",
  "No recent IMS sample. LTE signal alone does not confirm VoLTE.": "暂无近期 IMS 样本，不能由 LTE 信号判断 VoLTE。",
  "Health": "健康分",
  "Boot timeline · first observations": "启动时间轴 · 本次首次观测",
  "Previous boot": "上次启动",
  "This boot": "本次启动",
  "Observed resets": "观测到的复位次数",
  "Recovery unverified": "恢复待确认",
  "Recent changes": "近期状态变化"
} as const
