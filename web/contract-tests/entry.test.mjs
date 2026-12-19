import test from 'node:test'
import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { entryLabels, entryCopy } from '../src/i18n/entry.ts'
import { resolveSystemLanguage } from '../src/i18n/index.ts'

test('anonymous entry uses the gateway language and resolves Chinese before rendering', async () => {
  const session = await readFile(new URL('../src/state/session.ts', import.meta.url), 'utf8')
  const anonymous = session.slice(session.indexOf('if (!session.authenticated)'), session.indexOf('state.provisionRequired = false'))
  assert.match(anonymous, /await setSystemLanguage\(session\.language \|\| 'auto'\)/)
  assert.doesNotMatch(session, /setSystemLanguage\('en-US'\)/)
  assert.equal(resolveSystemLanguage('auto', ['zh-CN','en']), 'zh-CN')
  assert.equal(resolveSystemLanguage('auto', ['zh-Hant']), 'zh-TW')
  assert.equal(resolveSystemLanguage('de-DE', ['zh-CN']), 'de-DE')
})

test('every entry translation supplies a password hint, calling limit and local account note', () => {
  assert.equal(Object.keys(entryCopy).length, 9)
  for (const language of Object.keys(entryCopy)) {
    const copy = entryLabels(language)
    assert.match(copy.minimum, /\{n\}/)
    assert.match(copy.guard, /5/)
    assert.match(copy.privacy, /NAS/)
    assert.ok(Object.values(copy).every(value => value.trim().length > 0))
  }
  assert.deepEqual(entryLabels('unknown'), entryLabels('en-US'))
})
