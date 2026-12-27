// Sparse time-domain readings only. Keep the aggregate, never the samples.
export type SoundReading = {
  db: number | null
  silence: number
  longest: number
  clips: number
  frames: number
  peak: number | null
}
export type DuplexReadings = {
  up: SoundReading
  down: SoundReading
  upLoss: number | null
  upJitter: number | null
}
export function soundMeter() {
  let last: number | undefined,
    quietAt: number | undefined,
    longest = 0,
    frames = 0,
    clips = 0,
    peak: number | null = null
  function read(values: Float32Array | null, now: number): SoundReading {
    if (!values?.length || !Number.isFinite(now) || last === undefined || now - last > 500 || now < last)
      quietAt = undefined
    last = now
    let power = 0,
      near = 0,
      highest = 0
    if (values)
      for (const sample of values) {
        if (!Number.isFinite(sample)) {
          values = null
          break
        }
        power += sample * sample
        const v = Math.abs(sample)
        if (v >= 0.995) near++
        highest = Math.max(v, highest)
      }
    if (!values?.length) {
      quietAt = undefined
      return { db: null, silence: 0, longest, clips, frames, peak }
    }
    const db = Math.max(-96, Math.min(0, Math.round(10 * Math.log10(power / values.length))))
    peak = Math.max(peak ?? -96, db)
    frames++
    if (near >= Math.max(3, values.length * 0.005) || highest > 1.02) clips++
    if (db <= -55) quietAt ??= now
    else quietAt = undefined
    const silence = quietAt === undefined ? 0 : Math.floor((now - quietAt) / 1000)
    longest = Math.max(longest, silence)
    return { db, silence, longest, clips, frames, peak }
  }
  return read
}
export function diagnostic(s: SoundReading, history = false) {
  if (!s.frames || (!history && s.db == null)) return 'missing'
  if ((history ? s.longest : s.silence) >= 5) return 'quiet'
  if (s.clips >= 3 && s.clips / s.frames >= 0.015) return 'clipped'
  return 'observed'
}
