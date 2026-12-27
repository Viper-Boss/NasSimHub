import { API_ROOT, fixtureMode, get, writeJSON } from './client'

export interface SIPExtension {
  number: string
  name: string
  password?: string
  allowed_lines: string[]
  default_line: string
}

export type SIPGroup = {id:string; name:string; members:string[]}
export interface SIPLineRoute {
  group_id?: string
  no_answer?: string
  line_id: string
  selector: number
  ring: string[]
  sequential?: boolean
  ring_seconds?: number
  fallback?: string[]
  allow_transfer?: boolean
}

export interface SIPConfiguration {
  groups?:SIPGroup[]
  enabled: boolean
  administrator_id: string
  listen_ip: string
  port: number
  phone_network: string
  extensions: SIPExtension[]
  lines: SIPLineRoute[]
}

export interface SIPStatus {
  configuration: SIPConfiguration
  revision: string
  connected: boolean
  endpoints: { number: string; state: string }[]
}

export interface SIPSettingsResponse {
  available: boolean
  status?: SIPStatus
  issued_passwords?: Record<string, string>
}

export async function readSIPSettings(): Promise<SIPSettingsResponse> {
  if (fixtureMode) {
    return {
      available: true,
      status: {
        configuration: {
          enabled: false, administrator_id: '', listen_ip: '192.168.1.100',
          port: 5060, phone_network: '192.168.1.0/24', extensions: [], lines: []
        },
        revision: 'demo', connected: false, endpoints: []
      }
    }
  }
  return await get(`${API_ROOT}/settings/sip`) as SIPSettingsResponse
}

export async function saveSIPSettings(revision: string, configuration: SIPConfiguration): Promise<SIPSettingsResponse> {
  if (fixtureMode) throw new Error('Demo mode')
  return await writeJSON(`${API_ROOT}/settings/sip`, 'PUT', { revision, configuration }, 200) as SIPSettingsResponse
}
