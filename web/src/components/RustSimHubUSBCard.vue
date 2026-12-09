<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Activity, ChartNoAxesCombined, Cpu, HardDrive, RadioTower, Signal, Usb, Wifi } from '@lucide/vue'
import { rustSimHubUSBCopy } from '../i18n/rustSimHubUSB'
import type { USBDevice } from '../state/rustSimHubUSB'

const { device } = defineProps<{ device: USBDevice }>()
const { locale } = useI18n()
const copy = computed(() => rustSimHubUSBCopy(String(locale.value)))
const zh = computed(() => String(locale.value).startsWith('zh'))
const tr = (chinese: string, english: string) => zh.value ? chinese : english
const reading = computed(() => device.state === 'bound' ? device.telemetry : undefined)
const unknown = '—'
const number = (value: number | undefined, unit: string) => value == null ? unknown : `${value}${unit}`
const formatBytes = (value: number | undefined) => {
  if (value == null) return unknown
  if (value >= 1024 ** 3) return `${(value / 1024 ** 3).toFixed(2)} GiB`
  if (value >= 1024 ** 2) return `${(value / 1024 ** 2).toFixed(1)} MiB`
  if (value >= 1024) return `${(value / 1024).toFixed(1)} KiB`
  return `${value} B`
}
const used = (total?: number, available?: number) => total == null || available == null || available > total
  ? unknown : `${formatBytes(total - available)} / ${formatBytes(total)}`
const link = (connected?: boolean) => connected == null ? unknown
  : connected ? tr('已连接', 'Connected') : tr('未连接', 'Disconnected')
const addresses = (ipv4?: string | string[], ipv6?: string[]) =>
  [ipv4, ipv6].flat().filter(Boolean).join(' · ') || unknown
const cpu = ref<number>()
let last: { busy: number; total: number; uptime: number } | undefined
watch(reading, value => {
  const system = value?.system
  cpu.value = undefined
  if (!system || system.cpu_busy_ticks == null || system.cpu_total_ticks == null || system.uptime_seconds == null) {
    last = undefined
    return
  }
  const next = { busy: system.cpu_busy_ticks, total: system.cpu_total_ticks, uptime: system.uptime_seconds }
  if (last && next.uptime > last.uptime && next.total > last.total) {
    const busy = next.busy - last.busy
    const total = next.total - last.total
    if (busy >= 0 && busy <= total) cpu.value = Math.round(100 * busy / total)
  }
  last = next
}, { immediate: true })

const groups = computed(() => {
  const sample = reading.value
  const system = sample?.system ?? {}
  const wifi = sample?.wifi
  const mobile = sample?.mobile_data
  const cellular = sample?.cellular
  const sms = sample?.sms_storage
  const { radio, signal, usage } = cellular ?? {}
  const uptime = system.uptime_seconds
  return [
    { icon: Usb, title: tr('模组信息', 'Module information'), fields: [
      [tr('型号', 'Model'), device.model || unknown],
      [copy.value.capacity, formatBytes(device.bytes)],
      [tr('固件版本', 'Firmware version'), sample?.firmware_epoch ?? system.firmware_version ?? unknown],
      ...(sample?.voice_preference ? [[tr('通话模式偏好', 'Preferred call mode'), sample.voice_preference === 'nassimhub' ? 'NasSimHub USB' : tr('独立运行', 'Standalone')]] : []),
    ] },
    { icon: Activity, title: tr('系统运行', 'System runtime'), fields: [
      [tr('系统', 'OS'), system.os || unknown],
      [tr('内核', 'Kernel'), system.kernel || unknown],
      [tr('温度', 'Temperature'), number(system.temperature_c, ' °C')],
      [tr('运行时间', 'Uptime'), uptime == null ? unknown : `${Math.floor(uptime / 3600)}h ${Math.floor(uptime % 3600 / 60)}m`],
    ] },
    { icon: Cpu, title: tr('处理器与内存', 'CPU and memory'), fields: [
      [tr('CPU 占用 / 核数', 'CPU usage / cores'), `${number(cpu.value, '%')} / ${system.cpu_cores ?? unknown}`],
      [tr('内存', 'Memory'), used(system.memory_total_bytes, system.memory_available_bytes)],
    ] },
    { icon: HardDrive, title: tr('存储', 'Storage'), fields: [
      [tr('系统盘', 'System disk'), used(system.storage_total_bytes, system.storage_free_bytes)],
      [tr('数据盘', 'Data disk'), used(system.data_storage_total_bytes, system.data_storage_free_bytes)],
    ] },
    { icon: Wifi, title: 'Wi-Fi', fields: [
      [tr('连接状态', 'Connection'), link(wifi?.connected)],
      [tr('接口', 'Interface'), wifi?.interface || unknown],
      ['IPv4', addresses(wifi?.ipv4)],
      ['IPv6', addresses(wifi?.ipv6)],
    ] },
    { icon: RadioTower, title: tr('蜂窝网络', 'Cellular network'), fields: [
      [tr('移动数据', 'Mobile data'), link(mobile?.connected)],
      [tr('运营商', 'Carrier'), radio?.operator || radio?.operator_code || unknown],
      [tr('注册状态', 'Registration'), radio?.registration || radio?.state || unknown],
      ['IP', addresses(mobile?.ipv4, mobile?.ipv6)],
    ] },
    { icon: Signal, title: tr('信号质量', 'Signal quality'), fields: [
      [tr('接入技术', 'Radio technology'), signal?.technology?.toUpperCase() || unknown],
      ['RSRP', number(signal?.rsrp, ' dBm')], ['RSRQ', number(signal?.rsrq, ' dB')],
      ['SINR', number(signal?.sinr, ' dB')], ['RSSI', number(signal?.rssi, ' dBm')],
    ] },
    { icon: ChartNoAxesCombined, title: tr('SIM 与流量', 'SIM and data usage'), fields: [
      ['SIM', device.line_status ? copy.value.lines[device.line_status] : unknown],
      [tr('计量周期移动流量', 'Mobile data this billing period'), usage?.uncertain
        ? tr('计量待核对', 'Measurement unconfirmed') : formatBytes(usage?.total_bytes)],
      [tr('SIM 短信槽位', 'SIM SMS slots'), sms?.used_slots == null || sms.total_slots == null
        ? unknown : `${sms.used_slots} / ${sms.total_slots}`],
    ] },
  ]
})
</script>

<template>
  <article class="usb-card">
    <header class="usb-card__head">
      <h4>{{ device.model || 'RustSimHub' }}</h4>
      <span :class="{ 'usb-card__online': device.state === 'bound' }">{{ copy.states[device.state] }}</span>
    </header>
    <p v-if="!reading && device.state === 'bound'">{{ tr('已读取设备信息和 SIM 状态，暂未收到完整运行数据。', 'Device information and SIM status received. Full runtime readings are unavailable.') }}</p>
    <div class="usb-card__grid">
      <section v-for="group in groups" :key="group.title">
        <h5><component :is="group.icon" :size="17" aria-hidden="true" />{{ group.title }}</h5>
        <dl>
          <div v-for="[label, value] in group.fields" :key="label">
            <dt>{{ label }}</dt><dd>{{ value }}</dd>
          </div>
        </dl>
      </section>
    </div>
  </article>
</template>

<style scoped>
.usb-card { container-type: inline-size; padding: 16px; border: 1px solid var(--border); border-radius: 18px; background: color-mix(in srgb, var(--surface-subtle) 50%, transparent); }
.usb-card__head { display: flex; flex-wrap: wrap; align-items: baseline; gap: 12px; }
.usb-card__head h4, h5 { margin: 0; color: var(--text); }
.usb-card__head span, dt, p { color: var(--muted); font-size: 13px; }
.usb-card__head .usb-card__online { color: var(--success, #40c78c); }
.usb-card__grid { display: grid; gap: 12px; margin-top: 12px; grid-template-columns: minmax(0, 1fr); }
.usb-card__grid section { min-width: 0; padding: 14px; border: 1px solid var(--border); border-radius: 14px; background: var(--surface-subtle); }
h5 { display: flex; align-items: center; gap: 8px; font-size: 14px; }
h5 svg { flex: none; color: var(--accent); }
dl { margin: 6px 0 0; }
dl div { display: grid; grid-template-columns: minmax(0, .9fr) minmax(0, 1.1fr); gap: 10px; padding: 5px 0; }
dd { margin: 0; font-size: 13px; overflow-wrap: anywhere; }
@container (min-width: 29rem) { .usb-card__grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
@container (min-width: 62rem) { .usb-card__grid { grid-template-columns: repeat(4, minmax(0, 1fr)); } }
</style>
