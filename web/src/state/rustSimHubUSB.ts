import { computed, reactive, readonly } from 'vue'

export type USBDevice = {
  device_key: string
  generation: number
  model?: string
  bytes?: number
  state: 'available' | 'bound' | 'owned_elsewhere' | 'offline' | 'unverified'
  line_status?: 'ready' | 'absent' | 'locked' | 'observing' | 'unavailable'
  telemetry?: {
    voice_preference?: 'independent' | 'nassimhub'
    firmware_epoch?: number
    system: {
      firmware_version?: string; os?: string; kernel?: string
      cpu_cores?: number; cpu_busy_ticks?: number; cpu_total_ticks?: number
      load_1m?: number; temperature_c?: number; uptime_seconds?: number
      memory_total_bytes?: number; memory_available_bytes?: number
      storage_total_bytes?: number; storage_free_bytes?: number
      data_storage_total_bytes?: number; data_storage_free_bytes?: number
    }
    wifi?: { connected?: boolean; interface?: string; ipv4?: string; ipv6?: string[] }
    mobile_data?: { connected?: boolean; ipv4?: string[]; ipv6?: string[] }
    cellular?: {
      radio: { operator?: string; operator_code?: string; registration?: string; state?: string; signal_percent?: number }
      signal: { technology?: string; rsrp?: number; rsrq?: number; sinr?: number; rssi?: number }
      usage: { total_bytes?: number; uncertain?: boolean; period_start?: string; period_end?: string }
    }
    sms_storage: { used_slots?: number; total_slots?: number }
  }
}

type Scan = { devices: USBDevice[]; unavailable: number; unsupported: number }

const state = reactive({
  scan: null as Scan | null,
  reading: false,
  binding: false,
  error: false,
})
export const rustSimHubUSB = readonly(state)
export const rustSimHubUSBDevices = computed(() => (state.scan?.devices ?? []).map(device =>
  state.error && device.state === 'bound'
    ? { ...device, state: 'unverified' as const, line_status: undefined, telemetry: undefined }
    : device
))
export const attachedRustSimHubUSB = computed(() => rustSimHubUSBDevices.value.filter(
  device => device.state === 'bound' || device.state === 'offline' || device.state === 'unverified'
))
export const onlineRustSimHubUSB = computed(() => attachedRustSimHubUSB.value.filter(device => device.state === 'bound').length)

let generation = 0
let enabled = false
let request: AbortController | undefined
let timer: ReturnType<typeof setInterval> | undefined

export async function scanRustSimHubUSB(): Promise<void> {
  if (!enabled || request || state.binding) return
  const controller = new AbortController()
  request = controller
  state.reading = true
  try {
    const response = await fetch('/api/v1/nodes/rustsimhub-usb', {
      credentials: 'same-origin', cache: 'no-store', signal: controller.signal,
    })
    if (!response.ok) throw new Error('USB scan failed')
    const scan: Scan = await response.json()
    if (!Array.isArray(scan.devices)) throw new Error('Invalid USB scan response')
    if (controller.signal.aborted) return
    state.scan = scan
    state.error = false
  } catch {
    if (controller.signal.aborted) return
    state.error = true
  } finally {
    if (request === controller) {
      request = undefined
      state.reading = false
    }
  }
}

export function monitorRustSimHubUSB(): () => void {
  enabled = true
  void scanRustSimHubUSB()
  timer = setInterval(() => { void scanRustSimHubUSB() }, 15_000)
  return () => {
    enabled = false
    generation += 1
    clearInterval(timer)
    request?.abort()
    request = undefined
    Object.assign(state, { scan: null, reading: false, binding: false, error: false })
  }
}

export async function recordRustSimHubUSBBinding(device: USBDevice, bind: () => Promise<USBDevice>): Promise<void> {
  if (!enabled || state.binding || state.reading) return
  const session = generation
  state.binding = true
  try {
    const bound = await bind()
    if (session !== generation) return
    if (bound.device_key !== device.device_key || bound.state !== 'bound') throw new Error('Invalid USB binding receipt')
    if (state.scan) state.scan.devices = state.scan.devices.map(entry => entry.device_key === bound.device_key ? bound : entry)
    state.error = false
  } catch {
    if (session === generation) state.error = true
  } finally {
    if (session === generation) state.binding = false
  }
}
