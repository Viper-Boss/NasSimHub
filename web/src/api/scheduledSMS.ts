import { API_ROOT, fixtureMode, get, writeJSON } from './client'
import { ApiError } from './types'

export type ScheduledSMSDraft = { line_id: string; to: string; content: string }
export type ScheduledSMS = ScheduledSMSDraft & {
  id: string
  send_at: string
  request_id: string
  state: 'pending' | 'sending' | 'submitted' | 'canceled' | 'failed' | 'uncertain'
  reason?: string
}

const endpoint = API_ROOT + '/messages/scheduled'

function parseJob(value: unknown): ScheduledSMS {
  const job = value as Partial<ScheduledSMS> | null
  if (!job || !job.id || !job.line_id || !job.to || !job.content ||
      !job.send_at || !Number.isFinite(Date.parse(job.send_at)) ||
      !['pending', 'sending', 'submitted', 'canceled', 'failed', 'uncertain'].includes(job.state || '')) {
    throw new ApiError('定时任务响应无效，请刷新列表核对。', 0, 'invalid_response')
  }
  return job as ScheduledSMS
}

export async function listScheduledSMS(): Promise<ScheduledSMS[]> {
  if (fixtureMode) return []
  const response = await get(endpoint) as { items?: unknown[] }
  if (!Array.isArray(response?.items)) throw new ApiError('无法读取任务列表。', 0, 'invalid_response')
  return response.items.map(parseJob)
}

export async function scheduleSMS(input: ScheduledSMSDraft & { request_id: string; send_at: string }) {
  if (fixtureMode) throw new ApiError('演示模式无法预约真实短信。', 0, 'fixture')
  return parseJob(await writeJSON(endpoint, 'POST', input, 201))
}

export async function cancelScheduledSMS(id: string) {
  if (fixtureMode) throw new ApiError('演示模式无法取消真实任务。', 0, 'fixture')
  await writeJSON(endpoint, 'DELETE', { id }, 204)
}
