export type LinkReport = {
  state: string
  reason?: string
  since?: string
  failures: number
  last_path?: string
  next_probe?: string
  last_recovery?: string
  outage_seconds: number
  reconnected_by?: string
}
export type RadioBoot = {wifi?: number | null; modem?: number | null; last?: number | null; recovery?: number | null; resets?: number | null; reason: string}
export type Incident = {at: string; stage: string; reason?: string; uptime?: number; network: string; ims: string; signal?: number; temp?: number}
export type Layers = {
  management:string; sim:string; network:string; sms:string; voice:string; ims:string
  data_roaming_policy?:'home_only'|'allowed'
  bearer?:string; registration?:string; failure_at?:string; heartbeat?:string
  score:number|null; deductions?: {code:string; points:number}[]
  timeline?: {name:string; seconds:number}[]
}
export type SystemReport = {
  radio_boot?: RadioBoot
  previous_radio_boot?: RadioBoot
  schema: number
  age_seconds: number
  boot: string
  storage: string
  life_time_a: number
  life_time_b: number
  pre_eol: number
  free_mb: number
  write_mb: number
  read_only: boolean
  io_errors: number
  last_shutdown: string
  shutdown_seconds: number
  blocked_unit: string
  recovery: string
  attempts: number
}
export type Stability = { layers?: Layers; incidents?: Incident[]; availability?: LinkReport; system_health?: SystemReport }

const labels: Record<string, [string, string]> = {
  waiting: ['等待采样', 'Waiting for data'], online:['在线','Online'], offline:['失联','Offline'],
  retrying:['重连中','Reconnecting'], updating:['正在升级','Updating'], stale:['采样中断','Stale'],
  ok:['正常','OK'], degraded:['部分服务未就绪','Services starting'], critical:['异常','Critical'],
  warning:['预警','Warning'], normal:['正常','Normal'], slow:['耗时偏长','Slow'], incomplete:['未确认完成','Incomplete'],
  idle:['待命','Idle'], service:['已尝试恢复服务','Service recovery attempted'], network:['已尝试恢复网络','Network recovery attempted'],
  blocked:['条件受限','Guarded'], backoff:['暂停重试','Backing off'],
  restart:['重连后检测到重启','Restart detected on reconnect'], route_change:['已切换连接','Route changed'], reconnected:['连接已恢复','Reconnected'],
  identity:['设备身份或授权校验失败，请核对配对。','Check the device identity and pairing.'],
  refused:['连接被拒绝，请检查棒子上的 NAS 服务。','Connection refused. Check the NAS service on the stick.'],
  unreachable:['未找到可用路径，请检查连接和地址。','No route available. Check connections and addresses.'],
  timeout:['设备未及时响应，尚不能确定断电或断网。','Response timed out. Power and link state are unknown.'],
  mixed:['多条连接均失败，原因不同。','Multiple paths failed for different reasons.'],
  protocol:['设备回复异常，请核对软件版本。','Invalid response. Check software versions.'],
  line_changed:['线路在采样时发生变化，等待重新核对。','Line changed during polling. Waiting for a fresh sample.'],
  registration_changed:['驻网状态改变，等待复查。','Network registration changed. Waiting for recheck.'],
  usb:['USB','USB'], wifi:['Wi-Fi','Wi-Fi'], bluetooth:['蓝牙','Bluetooth']
}

export function statusLabel(code: string|undefined, zh: boolean) {
  if (code && Object.hasOwn(labels, code)) return labels[code]![zh ? 0 : 1]
  return zh ? '未知' : 'Unknown'
}

export function wear(n: number, zh:boolean) {
  if (!Number.isInteger(n) || n<1 || n>11) return statusLabel(undefined,zh)
  if (n===11) return zh ? '超过估计寿命' : 'Estimate exceeded'
  return (n-1)*10+'–'+n*10+'%'
}

export function healthWords(zh: boolean) {
  return {
    title: zh ? '系统健康' : 'System health',
    boot: zh ? '启动' : 'Boot',
    storage: zh ? '存储' : 'Storage',
    failed: zh ? '连续失败' : 'Failed checks',
    lastLink: zh ? '上次连接' : 'Last link',
    nextProbe: zh ? '预计重连' : 'Next attempt',
    outage: zh ? '中断约' : 'Outage ~',
    shutdown: zh ? '上次关机' : 'Previous shutdown',
    lastUnit: zh ? '最后等待的服务' : 'Last pending unit',
    recovery: zh ? '自动恢复' : 'Recovery',
    attempts: zh ? '次' : 'attempts',
    wear: zh ? 'eMMC 估计耗用 A / B' : 'eMMC wear A / B',
    eol: zh ? '寿命预警' : 'Pre-EOL',
    writes: zh ? '本次开机写入' : 'Writes since boot',
    errors: zh ? '错误' : 'errors',
    readonly: zh ? ' · 只读' : ' · Read-only',
    missing: zh ? '未收到有效的系统采样。请确认已安装健康服务。' : 'No current sample. Check the health service.',
  }
}
