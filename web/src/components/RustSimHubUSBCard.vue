<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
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
  if (!sample) return []
  const { system, wifi, mobile_data: mobile, cellular, sms_storage: sms } = sample
  const { radio, signal, usage } = cellular ?? {}
  const uptime = system.uptime_seconds
  return [
    { title: tr('系统资源', 'System resources'), fields: [
      [tr('固件版本', 'Firmware version'), sample.firmware_epoch ?? system.firmware_version ?? unknown],
      [tr('系统 / 内核', 'OS / kernel'), [system.os, system.kernel].filter(Boolean).join(' · ') || unknown],
      [tr('CPU 占用 / 核数', 'CPU usage / cores'), `${number(cpu.value, '%')} / ${system.cpu_cores ?? unknown}`],
      [tr('内存', 'Memory'), used(system.memory_total_bytes, system.memory_available_bytes)],
      [tr('系统盘', 'System disk'), used(system.storage_total_bytes, system.storage_free_bytes)],
      [tr('数据盘', 'Data disk'), used(system.data_storage_total_bytes, system.data_storage_free_bytes)],
      [tr('温度', 'Temperature'), number(system.temperature_c, ' °C')],
      [tr('运行时间', 'Uptime'), uptime == null ? unknown : `${Math.floor(uptime / 3600)}h ${Math.floor(uptime % 3600 / 60)}m`],
    ] },
    { title: tr('网络与信号', 'Network and signal'), fields: [
      ['Wi-Fi', [link(wifi?.connected), wifi?.interface, addresses(wifi?.ipv4, wifi?.ipv6)].filter(item => item && item !== unknown).join(' · ') || unknown],
      [tr('移动数据', 'Mobile data'), [link(mobile?.connected), addresses(mobile?.ipv4, mobile?.ipv6)].filter(item => item !== unknown).join(' · ') || unknown],
      [tr('运营商', 'Carrier'), radio?.operator || radio?.operator_code || unknown],
      [tr('注册状态', 'Registration'), radio?.registration || radio?.state || unknown],
      [tr('接入技术', 'Radio technology'), signal?.technology?.toUpperCase() || unknown],
      ['RSRP', number(signal?.rsrp, ' dBm')], ['RSRQ', number(signal?.rsrq, ' dB')],
      ['SINR', number(signal?.sinr, ' dB')], ['RSSI', number(signal?.rssi, ' dBm')],
      [tr('计量周期移动流量', 'Mobile data this billing period'), usage?.uncertain
        ? tr('计量待核对', 'Measurement unconfirmed') : formatBytes(usage?.total_bytes)],
      [tr('SIM 短信槽位', 'SIM SMS slots'), sms.used_slots == null || sms.total_slots == null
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
      <span v-if="device.line_status">{{ copy.lines[device.line_status] }}</span>
      <span v-if="device.bytes">{{ copy.capacity }} {{ formatBytes(device.bytes) }}</span>
    </header>
    <div v-if="groups.length" class="usb-card__grid">
      <section v-for="group in groups" :key="group.title">
        <h5>{{ group.title }}</h5>
        <dl>
          <div v-for="[label, value] in group.fields" :key="label">
            <dt>{{ label }}</dt><dd>{{ value }}</dd>
          </div>
        </dl>
      </section>
    </div>
    <p v-else-if="device.state === 'bound'">{{ tr('这版固件暂未提供 USB 运行状态。', 'This firmware does not report USB runtime details yet.') }}</p>
  </article>
</template>

<style scoped>
.usb-card { padding: 16px; border: 1px solid var(--border); border-radius: 16px; background: var(--surface-subtle); }
.usb-card__head, .usb-card__grid { display: flex; flex-wrap: wrap; align-items: baseline; gap: 12px; }
.usb-card__head h4, h5 { margin: 0; color: var(--text); }
.usb-card__head span, dt, p { color: var(--muted); font-size: 13px; }
.usb-card__head .usb-card__online { color: var(--success, #40c78c); }
.usb-card__grid section { flex: 1 1 250px; min-width: 0; margin-top: 10px; }
dl { margin: 6px 0 0; }
dl div { display: grid; grid-template-columns: 0.7fr 1fr; gap: 10px; padding: 5px 0; }
dd { margin: 0; font-size: 13px; overflow-wrap: anywhere; }
</style>
