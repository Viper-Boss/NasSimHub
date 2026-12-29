export const issues:Record<string,[string,string]>={
  line_pending:['管理在线，业务待确认','Management online, services pending'],modem_reset:['近期出现调制解调器复位','Recent modem reset'],ims_pending:['IMS 尚未确认','IMS not confirmed'],
  boot_fault:['启动检查异常','Boot check failed'],disk_risk:['存储异常','Storage at risk'],disk_warning:['存储预警','Storage warning'],
  slow_stop:['上次关机缓慢或未完成','Previous shutdown slow or incomplete'],recovery_paused:['自动恢复已退避','Recovery paused'],stale_link:['状态过期','Status stale'],
  sim_locked:['SIM 卡已锁定','SIM locked'], sim_absent:['未检测到 SIM 卡','SIM absent'],
  offline:['设备离线','Offline'], network:['未驻网','Not registered'], hot:['温度偏高','High temperature'],
  space:['应用空间不足','Low app space'], data:['数据分区不足','Low data space'],
  storage_error:['写入异常','Storage error'], sms:['短信同步重试中','Retrying SMS sync'], restart:['设备已重启','Restart detected']
}
// Only strings required for live alerts, the shell and active calls.
export const entryWords = {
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
  "deviceAlert": [
    "设备提醒 · ",
    "Device alert · "
  ],
} as const

export function fleetWord(language: string, key: keyof typeof entryWords) {
  return entryWords[key][language.startsWith('zh') ? 0 : 1]
}
