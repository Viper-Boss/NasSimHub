// This browser preference is scoped to the NAS origin. It contains no
// device identifiers, credentials, package names, or hardware readings.
const setting = 'nsh.stickCatalog.auto.v1'
const lastAttempt = 'nsh.stickCatalog.attempt.v1'
const day = 24 * 60 * 60 * 1000

export function automaticCatalogEnabled(): boolean {
  try { return window.localStorage.getItem(setting) === 'yes' }
  catch { return false }
}

export function setAutomaticCatalog(value: boolean): boolean {
  try {
    if (value) window.localStorage.setItem(setting, 'yes')
    else window.localStorage.removeItem(setting)
    return true
  } catch { return false }
}

// Reserve before fetching. A failed upstream request must not cause a check
// on every visit. Manual refresh is always available.
export function reserveCatalogCheck(now = Date.now()) {
  if (!automaticCatalogEnabled()) return 'off'
  try {
    const previous = Number(window.localStorage.getItem(lastAttempt))
    if (Number.isSafeInteger(previous) && previous > 0 && previous <= now && now - previous < day) {
      return 'recent'
    }
    window.localStorage.setItem(lastAttempt, String(now))
    return 'ready'
  } catch { return 'blocked' }
}

export type MicResult = 'micReady'|'micDenied'|'micMissing'|'micFailed'|'micInsecure'|'micUnsupported'|'micBusy'|'micPaused'

// Always stop our own tracks, including a grant that arrives after navigation.
// No recording, playback, audio graph or network connection is created.
export async function probeMicrophone(): Promise<MicResult> {
  if (window.isSecureContext === false) return 'micInsecure'
  let stream: MediaStream | undefined
  try {
    if (!navigator.mediaDevices?.getUserMedia) return 'micUnsupported'
    stream = await navigator.mediaDevices.getUserMedia({audio: true, video: false})
    const tracks = stream.getAudioTracks()
    if (!tracks.length) return 'micMissing'
    return tracks.some(t => t.readyState === 'live' && t.enabled && !t.muted) ? 'micReady' : 'micFailed'
  } catch (error) {
    const name = (error as {name?:string} | null)?.name
    if (name === 'NotAllowedError' || name === 'SecurityError') return 'micDenied'
    if (name === 'NotFoundError' || name === 'DevicesNotFoundError') return 'micMissing'
    if (name === 'NotReadableError' || name === 'TrackStartError') return 'micBusy'
    return 'micFailed'
  } finally {
    for (const track of stream?.getTracks() ?? []) track.stop()
  }
}
