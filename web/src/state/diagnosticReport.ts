import type { ModemDeckGateway } from '../api/gateway'
import { ApiError, type DiagnosticLogPage, type DiagnosticsSnapshot } from '../api/types'

const sampleSize = 500
type Reader = Pick<ModemDeckGateway, 'getDiagnostics' | 'listDiagnosticLogs'>

// Emit only literals chosen here, derived counts, and booleans. Never clone
// response objects, error strings, or arbitrary field names into a report.
function choice(value: unknown, allowed: readonly string[]): string {
  return allowed.find(item => item === value) ?? 'unknown'
}

function flag(value: unknown): boolean | null {
  return typeof value === 'boolean' ? value : null
}

function signal(value: unknown): string {
  if (typeof value !== 'number' || !(value >= 0 && value <= 100)) return 'unknown'
  if (value < 25) return 'weak'
  if (value < 60) return 'fair'
  return 'good'
}

function summarizeRuntime(snapshot: DiagnosticsSnapshot) {
  const { database, call_runtime, host_agent } = snapshot
  return {
    status: choice(snapshot.status, ['ok', 'degraded', 'unavailable']),
    database_available: flag(database.available),
    agent_connected: flag(host_agent.connected),
    agent_error: Boolean(host_agent.last_error),
    call_service_available: flag(call_runtime.available),
    lines: snapshot.lines.map((line, i) => ({
      slot: i + 1,
      state: choice(line.state, [
        'failed', 'initializing', 'locked', 'disabled', 'disabling', 'enabling',
        'enabled', 'searching', 'registered', 'disconnecting', 'connecting', 'connected'
      ]),
      has_failure: Boolean(line.failure_reason || line.failure_reason_code),
      registration: line.registration_state_known === true
        ? choice(line.registration_state, [
          'idle', 'home', 'searching', 'denied', 'roaming', 'home-sms-only', 'roaming-sms-only',
          'emergency-only', 'home-csfb-not-preferred', 'roaming-csfb-not-preferred', 'attached-rlos'
        ])
        : 'unknown',
      emergency_only: flag(line.emergency_only),
      signal: signal(line.signal_quality),
      radio_requested: line.radio_desired_enabled_known === true ? flag(line.radio_desired_enabled) : null,
      dial: flag(line.capabilities?.dial),
      messages: flag(line.capabilities?.message),
      media: flag(line.capabilities?.media)
    })),
    calls: snapshot.active_calls.map(call => {
      const idx = call.line_id ? snapshot.lines.findIndex(line => line.id === call.line_id) : -1
      return {
        slot: idx < 0 ? null : idx + 1,
        phase: choice(call.phase, ['dialing', 'ringing', 'connecting', 'active', 'ending', 'ended', 'failed']),
        bearer: choice(call.bearer, ['volte', 'vowifi', 'gsm', 'cs', 'circuit-switched']),
        media: flag(call.media_available)
      }
    })
  }
}

const components = [
  'app', 'application', 'database', 'http', 'host_agent', 'modemmanager', 'devices',
  'communication', 'communications', 'calls', 'media', 'messages', 'sip', 'airsim',
  'updates', 'networkruntime', 'runtime'
]

function summarizeLogs(page: DiagnosticLogPage) {
  const entries = page.entries.slice(-sampleSize)
  const issues = new Map<string, { warn: number; error: number }>()
  for (const { level, component } of entries) {
    if (level !== 'warn' && level !== 'error') continue
    const category = choice(component, components)
    const group = issues.get(category) ?? { warn: 0, error: 0 }
    group[level]++
    issues.set(category, group)
  }
  return {
    sampled: entries.length,
    truncated: page.truncated === true || page.entries.length > sampleSize,
    by_component: Object.fromEntries(issues)
  }
}

export async function collectDiagnosticReport(reader: Reader) {
  const [runtime, logs] = await Promise.allSettled([
    reader.getDiagnostics().then(summarizeRuntime),
    reader.listDiagnosticLogs({ limit: sampleSize }).then(summarizeLogs)
  ])
  for (const part of [runtime, logs]) {
    if (part.status === 'rejected' && part.reason instanceof ApiError &&
        [401, 403].includes(part.reason.status)) return null
  }
  if (runtime.status === 'rejected' && logs.status === 'rejected') return null
  return {
    format: 'NasSimHub.support.v1',
    runtime: runtime.status === 'fulfilled' ? runtime.value : null,
    logs: logs.status === 'fulfilled' ? logs.value : null
  }
}
