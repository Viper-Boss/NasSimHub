import { computed, onUnmounted, reactive, readonly } from 'vue'
import { fixtureMode, writeJSON } from '../api/client'

const hubBase = '/api/v1/settings/hub'

export type UpdateSettings = { auto: boolean; p2p: boolean; channel: 'stable' | 'beta' }
export type UpdateItem = {
  kind: string
  phase: 'available' | 'downloading' | 'verifying' | 'ready' | 'error' | 'idle'
  tag?: string
  epoch?: number
  done: number
  total: number
  via?: 'github' | 'bt'
  error?: 'download' | 'signature'
  targets?: number
}
export type UpdateStatus = {
  settings: UpdateSettings
  checking: boolean
  checked: string
  failed: boolean
  items: UpdateItem[]
  peers: number
  uploaded: number
  current: string
  native: boolean
  cached_worker: boolean
}

const state = reactive({ status: null as UpdateStatus | null, installing: false })
export const autoUpdateState = readonly(state)

const working = (item: UpdateItem) => item.phase === 'downloading' || item.phase === 'verifying'
export const hubItem = computed(() => state.status?.items.find(item => item.kind === 'hub'))
export const stickItems = computed(() => state.status?.items.filter(item => item.kind !== 'hub') ?? [])

/** One ring for everything in progress: weighted by size, so it never jumps back. */
export function progressOf(items: readonly UpdateItem[]): number {
  const active = items.filter(working)
  const total = active.reduce((sum, item) => sum + item.total, 0)
  return total > 0 ? Math.min(1, active.reduce((sum, item) => sum + item.done, 0) / total) : 0
}
export const isWorking = (items: readonly UpdateItem[]) => items.some(working)

async function call(input: Record<string, unknown>) {
  const result = await writeJSON(hubBase + '/auto-update', 'POST', input, 200, undefined, 12000) as UpdateStatus
  if (!Array.isArray(result?.items) || !result.settings) throw new Error('unexpected update status')
  state.status = result
}

export const checkUpdates = (download = false) => call({ action: download ? 'download' : 'check' })
export const saveUpdateSettings = (settings: UpdateSettings) => call({ action: 'settings', settings })

/** Install the verified package that is already on this gateway. */
export async function installHub() {
  const item = hubItem.value
  if (!item || item.phase !== 'ready' || state.installing || fixtureMode) return
  state.installing = true
  try {
    await writeJSON(hubBase + '/upgrade', 'POST',
      { action: 'install', channel: state.status?.settings.channel, tag: item.tag }, 200, undefined, 180000)
  } catch (error) {
    state.installing = false
    throw error
  }
  // The service restarts now. The ring keeps turning until the new version answers.
  void waitForInstall(item.tag)
}

async function waitForInstall(tag?: string) {
  for (let n = 0; n < 150; n++) {
    await new Promise(resolve => setTimeout(resolve, 4000))
    try {
      const result = await writeJSON(hubBase + '/upgrade', 'POST', { action: 'status', channel: 'stable', tag: '' }, 200, undefined, 8000) as
        { pending: boolean; job: { status?: string; tag?: string } }
      if (!result.pending && result.job.tag === tag && !['checking', 'switching'].includes(result.job.status ?? '')) break
    } catch { /* The gateway is restarting. */ }
  }
  state.installing = false
  await call({ action: 'status' }).catch(() => undefined)
}

let users = 0
let timer: ReturnType<typeof setTimeout> | undefined
async function poll() {
  clearTimeout(timer)
  if (document.visibilityState === 'visible') {
    // An older gateway or a restart must not disturb the page.
    await call({ action: 'status' }).catch(() => undefined)
  }
  clearTimeout(timer)
  if (users) timer = setTimeout(poll, state.status?.checking || isWorking(state.status?.items ?? []) ? 1500 : 60000)
}
export const refreshUpdates = poll

export function useAutoUpdate() {
  if (fixtureMode) return
  users++
  void poll()
  onUnmounted(() => {
    users--
    if (!users) clearTimeout(timer)
  })
}
