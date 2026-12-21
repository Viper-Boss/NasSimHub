import test from 'node:test'
import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'

test('Hub backup API, i18n, and console expose retention, size, failure status, missing recording warnings, and re-auth notes', async () => {
  const apiSrc = await readFile(new URL('../src/api/hubOps.ts', import.meta.url), 'utf8')
  const i18nSrc = await readFile(new URL('../src/i18n/hubOps.ts', import.meta.url), 'utf8')
  const consoleSrc = await readFile(new URL('../src/components/HubConsole.vue', import.meta.url), 'utf8')

  assert.match(apiSrc, /recording_index_count/)
  assert.match(apiSrc, /recording_files_included/)
  assert.match(apiSrc, /missing_recording_files/)
  assert.match(apiSrc, /reauthorization_required/)
  assert.match(apiSrc, /verifyHubBackup/)
  assert.match(apiSrc, /action:'verify-backup'/)

  assert.match(i18nSrc, /保留上限/)
  assert.match(i18nSrc, /总体积/)
  assert.match(i18nSrc, /上次失败/)
  assert.match(i18nSrc, /录音索引/)
  assert.match(i18nSrc, /归档音频/)
  assert.match(i18nSrc, /缺失文件/)
  assert.match(i18nSrc, /校验恢复/)
  assert.match(i18nSrc, /新 NAS 恢复后需重新授权/)

  assert.match(consoleSrc, /t\.keepLimit/)
  assert.match(consoleSrc, /t\.verifyBtn/)
  assert.match(consoleSrc, /t\.reauthHint/)
  assert.doesNotMatch(consoleSrc, /[\u3400-\u9fff]/u)
})
