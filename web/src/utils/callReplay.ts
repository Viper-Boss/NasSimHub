import type { Report } from '../state/quality'
import { faultKeys, type LevelHistory } from '../state/linkQuality'

// Offsets from local media observation. No phone number, call identifier,
// transcript or recording URL enters the quality report.
export type MediaTiming = {
  setupMs: number | null
  spanMs: number
  recordingMs?: number
  disconnectedMs?: number
  recoveredMs?: number
}
const bounded = (n: unknown, max = 86_400_000): n is number =>
  typeof n === 'number' && Number.isSafeInteger(n) && n >= 0 && n <= max

export function readTiming(raw?: MediaTiming): MediaTiming | undefined {
  if (!raw || !bounded(raw.spanMs)) return
  const timing: MediaTiming = {
    spanMs: raw.spanMs,
    setupMs: bounded(raw.setupMs) ? raw.setupMs : null
  }
  if (bounded(raw.recordingMs, timing.spanMs)) timing.recordingMs = raw.recordingMs
  if (bounded(raw.disconnectedMs, timing.spanMs)) {
    timing.disconnectedMs = raw.disconnectedMs
    if (bounded(raw.recoveredMs, timing.spanMs) && raw.recoveredMs >= raw.disconnectedMs)
      timing.recoveredMs = raw.recoveredMs
  }
  return timing
}

export function replay(report: Report) {
  const timing = readTiming(report.timing)
  const setup = timing?.setupMs ?? null
  const offset = setup ?? 0
  const duration = timing?.spanMs ?? (bounded(report.seconds, 86400) ? report.seconds * 1000 : 0)
  const end = duration + offset
  const history = report.history
  const faultEvents = faultKeys.flatMap(kind => {
    const sec = history?.faults[kind]
    return bounded(sec) && sec * 1000 <= duration ? [{ kind, at: sec * 1000 + offset }] : []
  })
  const first = report.firstAudioMs
  const events = [
    {kind: 'answered', at: setup === null ? null : 0},
    {kind: 'monitor', at: offset},
    {kind: 'first', at: setup !== null && bounded(first, end + 1) && first >= setup ? Math.min(first,end) : null},
    {kind: 'recording', at: timing?.recordingMs == null ? null : offset + timing.recordingMs},
    {kind: 'disconnected', at: timing?.disconnectedMs == null ? null : offset + timing.disconnectedMs},
    ...(timing?.recoveredMs == null ? [] : [{kind:'recovered', at:offset + timing.recoveredMs} as const]),
    ...faultEvents,
    {kind:'stop', at:timing ? end : null}
  ] as const
  return {
    offset, end, setup,
    known: events.filter(e=>e.at!==null).sort((a,b)=>a.at!-b.at!),
    unknown: events.filter(e=>e.at===null)
  }
}

export function peaksAt(history: LevelHistory | undefined, elapsedMs: number) {
  if (!history || elapsedMs < 0) return [null, null]
  const index = Math.floor(elapsedMs / (1000 * history.span))
  return [history.up[index] ?? null, history.down[index] ?? null]
}
