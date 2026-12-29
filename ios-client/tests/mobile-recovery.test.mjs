import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import test from 'node:test'

const swift = name => readFile(new URL('../ios/App/App/ModemDeck' + name + '.swift', import.meta.url), 'utf8')

test('foreground recovery uses CallKit push identity and requires a current, allowed, available line', async () => {
  const [session, native, api] = await Promise.all(['Session', 'Native', 'API'].map(swift))
  assert.match(api, /func activeCallSnapshot[\s\S]*?path: "\/api\/v1\/calls\/active"/)
  assert.match(session, /api\.activeCallSnapshot\(\)[\s\S]*?generation == refreshGeneration[\s\S]*?Set\(values\.1\.lines\.map[\s\S]*?recoverIncomingCall/)
  assert.match(session, /networkInterfaces != interfaces[\s\S]*?restartLiveCallStream\(\)/)
  assert.match(native, /"callkit\\0"[\s\S]*?SHA256\.hash[\s\S]*?0x50[\s\S]*?0x80/)
  assert.match(native, /func recoverIncomingCall[\s\S]*?\.active[\s\S]*?pendingOutgoingCalls\.isEmpty[\s\S]*?allowedLines\.contains[\s\S]*?"ringing"[\s\S]*?"available"[\s\S]*?endedCallUUIDs[\s\S]*?reportIncomingCall/)
})

test('assistant invites require an unexpired ticket and an explicit acceptance', async () => {
  const view = await swift('CallViews')
  assert.match(view, /expiry > Date\(\)[\s\S]*?assistantTakeover == true && receipt\.state == "invited"[\s\S]*?invited = true/)
  assert.match(view, /"Accept here"[\s\S]*?receiving = true[\s\S]*?\.disabled\(receiving \|\| Date\(\) >= deadline\)/)
  assert.match(view, /receipt\.state == "waiting", let digits = receipt\.code/)
  assert.match(view, /task\(id: receiving\)[\s\S]*?guard receiving, let target[\s\S]*?receiveHandoff/)
})
