import { API_ROOT, fixtureMode, get, writeJSON } from './client'

const base = API_ROOT + '/settings/rustsimhub-bluetooth'

export interface BluetoothCandidate {
  mac: string
  wifi_ip?: string
  capacity_mib?: number
  boot_slot?: 'A' | 'B'
  firmware_version?: number
}

export interface BluetoothBinding {
  mac: string
  line_id: string
  device_only?: boolean
}

function object(value: unknown): Record<string, unknown> {
  if (!value || typeof value !== 'object' || Array.isArray(value)) {
    throw new Error('Invalid Bluetooth response')
  }
  return value as Record<string, unknown>
}

function macAddress(value: unknown): string {
  if (typeof value !== 'string' || !/^(?:[0-9a-f]{2}:){5}[0-9a-f]{2}$/i.test(value)) {
    throw new Error('Invalid Bluetooth address')
  }
  return value.toLowerCase()
}

function binding(value: unknown): BluetoothBinding {
  const result = object(value)
  if (typeof result.line_id !== 'string' || !result.line_id) {
    throw new Error('Invalid Bluetooth binding')
  }
  return { mac: macAddress(result.mac), line_id: result.line_id, device_only: result.device_only === true }
}

function optionalNumber(value: unknown): number | undefined {
  if (value === undefined) return undefined
  if (typeof value !== 'number' || !Number.isInteger(value) || value < 1 || value > 65535) {
    throw new Error('Invalid Bluetooth device information')
  }
  return value
}

function candidate(value: unknown): BluetoothCandidate {
  const result = object(value)
  if (result.wifi_ip !== undefined && typeof result.wifi_ip !== 'string') {
    throw new Error('Invalid Bluetooth device information')
  }
  if (result.boot_slot !== undefined && result.boot_slot !== 'A' && result.boot_slot !== 'B') {
    throw new Error('Invalid Bluetooth boot slot')
  }
  return {
    mac: macAddress(result.mac), wifi_ip: result.wifi_ip, boot_slot: result.boot_slot,
    capacity_mib: optionalNumber(result.capacity_mib), firmware_version: optionalNumber(result.firmware_version),
  }
}

export async function getBluetoothBindings(): Promise<{ available: boolean; enabled: boolean; bindings: BluetoothBinding[] }> {
  if (fixtureMode) return { available: false, enabled: false, bindings: [] }
  const result = object(await get(base))
  if (result.available === false) return { available: false, enabled: false, bindings: [] }
  if (result.available !== true || typeof result.enabled !== 'boolean' || !Array.isArray(result.bindings)) {
    throw new Error('Invalid Bluetooth settings')
  }
  return { available: true, enabled: result.enabled, bindings: result.bindings.map(binding) }
}

export async function setBluetoothEnabled(enabled: boolean, signal: AbortSignal): Promise<void> {
  const result = object(await writeJSON(base + '/enabled', 'POST', { enabled }, 200, signal))
  if (result.enabled !== enabled) throw new Error('Bluetooth setting not confirmed')
}

export async function scanBluetoothCandidates(signal: AbortSignal): Promise<BluetoothCandidate[]> {
  const result = await writeJSON(base + '/scan', 'POST', {}, 200, signal)
  if (!Array.isArray(result)) throw new Error('Invalid Bluetooth scan')
  return result.map(candidate)
}

export async function pairBluetoothCandidate(stick: BluetoothCandidate, lineID: string, code: string, signal: AbortSignal, replaceExisting = false): Promise<BluetoothBinding> {
  if (!/^[0-9]{6}$/.test(code)) throw new Error('Invalid Bluetooth pairing input')
  const result = binding(await writeJSON(base + '/pair', 'POST',
    { candidate: stick, line_id: lineID, code, ...(replaceExisting ? { replace_existing: true } : {}) }, 201, signal))
  if (result.mac !== stick.mac || (lineID ? result.line_id !== lineID : !result.device_only)) {
    throw new Error('Pairing receipt did not match the chosen stick or line')
  }
  return result
}

export async function verifyBluetoothBinding(expected: BluetoothBinding): Promise<void> {
  const result = object(await get(base + '/verify?line_id=' + encodeURIComponent(expected.line_id)))
  const current = binding(result)
  if (result.verified !== true || current.mac !== expected.mac || current.line_id !== expected.line_id) {
    throw new Error('Verification did not match the chosen binding')
  }
}
