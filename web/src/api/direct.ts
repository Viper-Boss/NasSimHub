import { API_ROOT, fixtureMode, get, writeJSON } from './client'

// Direct connections between paired NAS (internal/direct on the server).

export interface DirectSettings { enabled: boolean; name: string; listen_port: number; relay: boolean }
export interface DirectPeer {
  route?: { path: string; at: string; changed: string; reason: string; round_trip_ms?: number }
  id: string
  name: string
  check_code: string
  state: 'connected' | 'searching' | 'punching' | 'waiting' | 'off'
  reason: string
  path: string
  since: string | null
  last_seen: string | null
  relayed: boolean
  ended: boolean
  waiting: number
  share_sms: boolean
  share_calls: boolean
  line_ids: string[]
}
export interface DirectStatus {
  settings: DirectSettings
  running: boolean
  error: string
  network: {
    dht: 'unknown' | 'ok' | 'unreachable'
    nat: 'unknown' | 'open' | 'stable' | 'changing'
    ipv6: boolean
    port: number
    nkn: boolean
  }
  pairing: { code: string; state: 'waiting' | 'done' | 'failed'; reason: string; peer_id: string; expires_at: string } | null
  peers: DirectPeer[]
}
export interface DirectMessage {
  peer_id: string
  message_id: string
  peer_name: string
  kind: string
  line: string
  sender: string
  body: string
  occurred_at: string
  read: boolean
}

const root = `${API_ROOT}/settings/direct`
const demo: DirectStatus = {
  settings: { enabled: true, name: '演示 NAS', listen_port: 47820, relay: false },
  running: true, error: '',
  network: { dht: 'ok', nat: 'stable', ipv6: true, port: 47820, nkn: false },
  pairing: null,
  peers: [
    {
      id: 'demo-a', name: '演示办公室', check_code: '204 816', state: 'connected', reason: '', path: 'ipv6',
      since: null, last_seen: null, relayed: false, ended: false, waiting: 0, share_sms: true, share_calls: false, line_ids: []
    },
    {
      id: 'demo-b', name: '演示老家', check_code: '551 037', state: 'waiting', reason: 'nat', path: '',
      since: null, last_seen: null, relayed: false, ended: false, waiting: 2, share_sms: false, share_calls: false, line_ids: []
    }
  ]
}
const demoMessages: DirectMessage[] = [{
  peer_id: 'demo-a', message_id: '1', peer_name: '演示办公室', kind: 'incoming_sms', line: '主卡', sender: '+12025550106',
  body: '演示短信', occurred_at: '2026-12-25T08:00:00Z', read: false
}]

function status(value: unknown): DirectStatus {
  const result = value as DirectStatus | null
  if (!result?.settings || !result.network) throw new Error('Invalid direct link response.')
  result.peers ??= []
  for (const peer of result.peers) peer.line_ids ??= []
  return result
}
async function change(path: string, method: 'POST' | 'PUT' | 'DELETE', input: unknown): Promise<DirectStatus> {
  if (fixtureMode) throw new Error('demo')
  return status(await writeJSON(root + path, method, input, 200))
}

export const loadDirect = async () => fixtureMode ? structuredClone(demo) : status(await get(root))
export async function probeDirect(id: string) {
  if (fixtureMode) throw new Error('demo')
  return status(await writeJSON(root + '/probe','POST',{ id },200,undefined,45000))
}
export const saveDirect = (settings: DirectSettings) => change('', 'PUT', settings)
export const startDirectPairing = (code: string) => change('/pairing', 'POST', { code })
export const cancelDirectPairing = () => change('/pairing', 'DELETE', {})
export const saveDirectPeer = ({ id, name, share_sms, share_calls, line_ids }: DirectPeer) =>
  change('/peers', 'PUT', { id, name, share_sms, share_calls, line_ids })
export const removeDirectPeer = (id: string) => change('/peers?id=' + encodeURIComponent(id), 'DELETE', {})

export async function loadDirectMessages(): Promise<{ messages: DirectMessage[]; unread: number }> {
  if (fixtureMode) return { messages: structuredClone(demoMessages), unread: 1 }
  return await get(root + '/messages') as { messages: DirectMessage[]; unread: number }
}
export async function readDirectMessages(): Promise<void> {
  if (fixtureMode) throw new Error('demo')
  await writeJSON(root + '/messages', 'POST', {}, 204)
}
export async function deleteDirectMessages(message?: DirectMessage): Promise<void> {
  if (fixtureMode) throw new Error('demo')
  const query = message ? '?' + new URLSearchParams({ peer: message.peer_id, id: message.message_id }) : ''
  await writeJSON(root + '/messages' + query, 'DELETE', {}, 204)
}
