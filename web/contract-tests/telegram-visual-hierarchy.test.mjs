import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'

const form = readFileSync(
  new URL('../src/components/TelegramSettingsForm.vue', import.meta.url),
  'utf8'
)
test('Telegram editor uses distinct identity, owner, event, and line sections', () => {
  assert.match(
    form,
    /telegram-form-heading__copy[\s\S]*displayName\.trim\(\)[\s\S]*<small>Telegram Bot<\/small>/
  )
  assert.match(
    form,
    /telegram-bot-identity[\s\S]*<KeyRound[\s\S]*t\('telegram\.botSettings'\)/
  )
  assert.match(
    form,
    /telegram-access-source[\s\S]*t\('telegram\.botOwner'\)[\s\S]*assignedUserOptions/
  )
  assert.doesNotMatch(form, /t\('telegram\.manualScope'\)|scopeSource/)
  assert.match(
    form,
    /telegram-event-options[\s\S]*<MessageSquareText[\s\S]*<PhoneMissed/
  )
  assert.match(
    form,
    /<SettingsLineScopeList[\s\S]*:options="lineScopeOptions"/
  )
})

test('Telegram opens as one destination editor without a second target list', () => {
  assert.doesNotMatch(form, /SettingsMasterDetail|#sidebar/)
  assert.match(form, /class="telegram-unit-editor"/)
  assert.match(form, /@media \(max-width: 860px\)/)
})
