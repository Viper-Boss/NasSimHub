import type { CallRecordingSegment } from '../api/types'

const limit = 12 * 1024 * 1024
export type Check =
  | 'waiting' | 'empty' | 'failed' | 'partial' | 'unavailable' | 'large'
  | 'mismatch' | 'invalid' | 'truncated' | 'time' | 'ok' | 'notRead'

export function recordingStatus(r: CallRecordingSegment): Check | undefined {
  if (r.status === 'pending' || r.status === 'recording') return 'waiting'
  if (r.failure_code === 'no_audio') return 'empty'
  if (r.status === 'failed') return 'failed'
  if (!r.size_bytes) return 'empty'
  if (!r.playable || !r.download_url) return 'unavailable'
  if (r.failure_code) return 'partial'
}

export function earlyEnd(actual: number, expected: number) {
  // The API rounds down to whole seconds. Allow for Opus pre-skip and
  // small discrepancies in media clocks. Pausing/seeking is not an end.
  return Number.isFinite(actual) && actual >= 0 && expected - actual > 1
}

const table = Uint32Array.from({ length: 256 }, (_, k) => {
  let n = k << 24
  for (let i = 0; i < 8; i++) n = (n << 1) ^ (n < 0 ? 0x04c11db7 : 0)
  return n >>> 0
})

function validCRC(page: Uint8Array, checksum: number) {
  let crc = 0
  for (let i = 0; i < page.length; i++) {
    const byte = i >= 22 && i < 26 ? 0 : page[i]!
    crc = (crc << 8) ^ table[(crc >>> 24) ^ byte]!
  }
  return (crc >>> 0) === checksum
}

type Result = { code: Check; seconds?: number }

// The native recorder writes a single stream: OpusHead, OpusTags, then
// one packet per page with the EOS flag on the final packet. This checks
// its container only. It neither plays the file nor claims audio was heard.
export function auditOgg(bytes: Uint8Array, expected: number): Result {
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength)
  const le = (i:number) => view.getUint32(i, true)
  let offset = 0, serial = 0, sequence = 0, samples = 0, eos = false
  while (offset < bytes.length) {
    if (offset + 27 > bytes.length) return {code:'truncated'}
    const flags = bytes[offset + 5]!
    const segments = bytes[offset + 26]!
    const body = offset + 27 + segments
    if (body > bytes.length) return {code:'truncated'}
    if (sequence === 0) serial = le(offset + 14)
    if (eos || view.getUint32(offset) !== 0x4f676753 || bytes[offset+4] !== 0 ||
        le(offset + 14) !== serial || le(offset + 18) !== sequence ||
        (sequence === 0 ? flags !== 2 : flags !== 0 && flags !== 4)) return {code:'invalid'}
    let end = body
    for (let i = offset + 27; i < body; i++) end += bytes[i]!
    if (end > bytes.length) return {code:'truncated'}
    if (!validCRC(bytes.subarray(offset,end), le(offset + 22))) return {code:'invalid'}
    if (sequence < 2) {
      const header = sequence === 0 ? 'OpusHead' : 'OpusTags'
      if (end - body < (sequence === 0 ? 19 : 16) ||
          !header.split('').every((c,i) => bytes[body+i] === c.charCodeAt(0))) return {code:'invalid'}
    } else {
      const next = le(offset + 6) + le(offset + 10) * 2 ** 32
      if (end === body) return {code:'empty'}
      if (!Number.isSafeInteger(next) || next <= samples) return {code:'invalid'}
      samples = next
    }
    eos = (flags & 4) !== 0
    offset = end
    sequence++
  }
  if (sequence && sequence < 2) return {code:'truncated'}
  if (!samples) return {code:'empty'}
  if (!eos) return {code:'truncated'}
  // Compare the recorded packet time, not wall duration (hold and pause
  // periods need not be part of the recording). Opus granules use 48 kHz.
  const seconds = samples / 48000
  const matches = seconds >= expected - 0.1 && seconds < expected + 1.1
  return {code: matches ? 'ok' : 'time', seconds}
}

export async function checkRecording(r: CallRecordingSegment, signal: AbortSignal): Promise<Result> {
  const state = recordingStatus(r)
  if (state && state !== 'partial') return {code:state}
  if (r.size_bytes > limit) return {code:'large'}
  const url = '/api/v1/calls/' + encodeURIComponent(r.call_id) +
    '/recordings/' + encodeURIComponent(r.id) + '/download'
  if (r.download_url !== url || [r.call_id,r.id].some(id=>!id || id === '.' || id === '..'))
    return {code:'notRead'}
  const response = await fetch(url,{signal,mode:'same-origin',credentials:'same-origin',cache:'no-store',redirect:'error'})
  const length = response.headers.get('content-length')
  if (response.status !== 200 || !response.body ||
      response.headers.get('content-type')?.split(';')[0]?.trim().toLowerCase() !== 'audio/ogg') {
    await response.body?.cancel()
    return {code:'notRead'}
  }
  if (length && Number(length) !== r.size_bytes) {
    await response.body.cancel()
    return {code:'mismatch'}
  }
  const reader = response.body.getReader()
  const bytes = new Uint8Array(r.size_bytes)
  let offset = 0
  try {
    while (true) {
      const chunk = await reader.read()
      if (signal.aborted) return {code:'notRead'}
      if (chunk.done) break
      if (offset + chunk.value.length > bytes.length) return {code:'mismatch'}
      bytes.set(chunk.value,offset)
      offset += chunk.value.length
    }
  } finally {
    await reader.cancel().catch(()=>{})
  }
  if (offset !== bytes.length) return {code:'mismatch'}
  return auditOgg(bytes,r.duration_seconds)
}
