import { API_ROOT, fixtureMode, writeJSON } from './client'
import type { LibraryQuery, ArchiveRecord, RuleSettings, LibraryPage } from '../utils/smsLibrary'

export type LibraryCommand =
  | { action: 'brands' }
  | { action: 'brand'; correction: { id: string; mode: 'set' | 'exclude' | 'reset'; label: string } }
  | { action: 'search'; query: LibraryQuery & { cursor?: string } }
  | { action: 'junk' | 'keep' | 'auto' | 'archive' | 'purge'; ids: string[] }
  | { action: 'rules'; rules: RuleSettings }
  | { action: 'restore'; records: ArchiveRecord[] }
export async function messageLibrary(cmd: LibraryCommand, signal: AbortSignal) {
  if (fixtureMode) throw new Error('fixture')
  const result = (await writeJSON(
    API_ROOT + '/messages/library',
    'POST',
    cmd,
    200,
    signal,
    20000
  )) as LibraryPage
  if (!result || !Number.isInteger(result.count) || !Number.isInteger(result.duplicates))
    throw new Error('invalid')
  if (
    cmd.action === 'search' &&
    (!Array.isArray(result.rows) ||
      !result.rules ||
      !Number.isFinite(Date.parse(result.now)) ||
      (result.next && !/^[1-9]\d*$/.test(result.next)))
  )
    throw new Error('invalid')
  return result
}
