import { API_ROOT, fixtureMode, get, writeJSON } from './client'

export type HubDocument<T> = { revision: number; value: T }
const sample = new Map<string, HubDocument<unknown>>()
export const hubBase = API_ROOT + '/settings/hub'
export async function getHubData<T>(key: string, fallback: T): Promise<HubDocument<T>> {
  const data = (fixtureMode ? sample.get(key) ?? { revision: 0, value: null }
    : await get(hubBase + '/data?key=' + encodeURIComponent(key))) as HubDocument<T>
  if (!Number.isSafeInteger(data?.revision)) throw new Error('无法读取网关配置')
  return {revision:data.revision,value: data.value ?? fallback}
}
export async function putHubData<T>(key: string, value: T, revision: number, transfer?: {source:string;target:string;confirmed:boolean}): Promise<HubDocument<T>> {
  if (fixtureMode) {
    if (revision !== (sample.get(key)?.revision ?? 0)) throw new Error('配置已更新，请重新读取')
    const next = { revision: revision + 1, value: JSON.parse(JSON.stringify(value)) as T }
    sample.set(key, next)
    return next
  }
  return await writeJSON(hubBase + '/data?key=' + encodeURIComponent(key), 'PUT', {value,revision,...(transfer?{transfer}:{})}, 200) as HubDocument<T>
}
