import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'

const form = readFileSync(
  new URL('../src/components/TelegramSettingsForm.vue', import.meta.url),
  'utf8'
)

test('the destination editor cancels locally and deletes only a saved bot', () => {
  assert.match(form, /v-if="creating"[\s\S]*?@click="emit\('close'\)"/)
  assert.match(form, /v-else-if="selectedUnit"[\s\S]*?@click="remove"/)
  assert.match(form, /if \(!deleteConfirm\.value\)[\s\S]*?return[\s\S]*?await deleteTelegramUnit\(unit\)/)
})

test('the editor uses the stored revision and returns to the list after saving', () => {
  const submit = form.slice(form.indexOf('async function submit'), form.indexOf('async function remove'))
  assert.match(submit, /await saveTelegramUnit\([\s\S]*revision: current.revision[\s\S]*current\?\.id[\s\S]*emit\('close'\)/)
  assert.match(submit, /botToken\.value\.trim\(\) \? \{ bot_token:/)
})
