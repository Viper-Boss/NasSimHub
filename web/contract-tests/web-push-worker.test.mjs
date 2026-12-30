import assert from 'node:assert/strict'
import test from 'node:test'
import { readFile } from 'node:fs/promises'
import { runInNewContext } from 'node:vm'

const source = await readFile(new URL('../public/nassimhub-sw.js', import.meta.url), 'utf8')

function worker(pages = [], language = 'zh-CN') {
  const handlers = {}
  const shown = []
  const opened = []
  let skipped = false
  runInNewContext(source, {
    URL, Response, navigator: { language },
    self: {
      location: { origin: 'https://gateway.example' },
      addEventListener(type, handler) { handlers[type] = handler },
      skipWaiting() { skipped = true },
      registration: { async showNotification(title, options) { shown.push({ title, ...options }) } },
      clients: { async matchAll() { return pages }, async openWindow(path) { opened.push(path) } }
    }
  })
  async function dispatch(type, event) {
    let work
    handlers[type]({ ...event, waitUntil(promise) { work = promise } })
    await work
  }
  return {
    shown, opened, handlers,
    skipped: () => skipped,
    push: message => dispatch('push', { data: message === undefined ? null : { json: () => message } }),
    click: notification => dispatch('notificationclick', { notification: { close() {}, ...notification } })
  }
}
const sms = {
  kind: 'sms', tag: 'modemdeck-sms-7', language: 'zh', id: '7', thread: 'a198f82f29685e53',
  from: '演示联系人', line: '主卡', body: '演示短信', at: 1
}

test('voicemail alerts omit caller previews and open the family inbox', async () => {
  const sw = worker()
  await sw.push({ ...sms, kind: 'voicemail', tag: 'voicemail-test' })
  const [item] = sw.shown
  assert.equal(item.title, '收到一条语音留言')
  assert.equal(item.body.includes(sms.body), false)
  await sw.click(item)
  assert.deepEqual(sw.opened, ['/calls?voicemail=1'])
})

test('reminders remain private even with legacy SMS preview fields and open the task list', async () => {
  const sw = worker()
  await sw.push({ ...sms, kind: 'reminder', tag: 'followup-demo' })
  const [item] = sw.shown
  assert.equal(item.title, '通信待办已到期')
  for (const value of [sms.from, sms.line, sms.body, sms.thread]) {
    assert.equal(JSON.stringify(item).includes(value), false)
  }
  await sw.click(item)
  assert.deepEqual(sw.opened, ['/center/followups'])
})

test('a message shows who wrote, on which line, and opens its conversation', async () => {
  const sw = worker()
  await sw.push(sms)
  const [item] = sw.shown
  assert.equal(item.title, '演示联系人 · 主卡')
  assert.equal(item.body, '演示短信')
  assert.equal(item.tag, 'modemdeck-sms-7')
  assert.equal(item.silent, false)
  assert.equal(item.data.path, '/messages?push=a198f82f29685e53')
  await sw.click(item)
  assert.deepEqual(sw.opened, ['/messages?push=a198f82f29685e53'])
})

test('a message from another NAS opens the page that holds it', async () => {
  const push = worker()
  await push.push({ ...sms, remote: true, thread: undefined })
  await push.push({ ...sms, kind: 'missed', remote: true })
  assert.deepEqual(push.shown.map(item => item.data.path), ['/network/direct', '/network/direct'])
})

test('hidden content says only what happened, in the account language', async () => {
  const sw = worker([], 'zh-CN')
  await sw.push({ kind: 'missed', tag: 'modemdeck-missed-1', language: 'en' })
  assert.equal(sw.shown[0].title, 'Missed call')
  assert.equal(sw.shown[0].data.path, '/calls?filter=missed')
  await sw.push({ kind: 'sms', language: 'zh' })
  assert.equal(sw.shown[1].title, '新短信')
})

test('every push shows something, even one it cannot read', async () => {
  const sw = worker()
  await sw.push(undefined)
  await sw.push(null)
  assert.equal(sw.shown.length, 2)
  assert.equal(sw.shown[0].data.path, '/messages')
})

test('a payload cannot send the click anywhere else', async () => {
  const sw = worker()
  await sw.push({ ...sms, thread: '../../evil?x=' })
  assert.equal(sw.shown[0].data.path, '/messages')
})

test('quiet hours and a page being watched make it silent, a test never is', async () => {
  const quiet = worker()
  await quiet.push({ ...sms, silent: true })
  assert.equal(quiet.shown[0].silent, true)
  const watching = worker([{ visibilityState: 'visible' }])
  await watching.push(sms)
  await watching.push({ kind: 'test', tag: 'nassimhub-push-test' })
  assert.deepEqual(watching.shown.map(item => item.silent), [true, false])
})

test('a click reuses the open page without reloading it', async () => {
  const messages = []
  let focused = 0
  const sw = worker([{
    visibilityState: 'hidden',
    postMessage: message => messages.push({ ...message }),
    focus: async () => { focused += 1 },
    navigate() { throw new Error('a reload would drop a call') }
  }])
  await sw.click({ tag: 'modemdeck-call-1', data: null })
  assert.deepEqual(messages, [{ type: 'nassimhub-open', path: '/', tag: 'modemdeck-call-1' }])
  assert.equal(focused, 1)
  assert.deepEqual(sw.opened, [])
})

test('an updated worker takes over at once, or old browsers would swallow pushes', () => {
  const sw = worker()
  sw.handlers.install()
  assert.equal(sw.skipped(), true)
})

test('clicks reject unexpected paths and recover if the last tab disappeared', async () => {
  const sw = worker([{visibilityState:'visible',focus:async()=>{throw new Error('closed')}}])
  for (const path of ['https://other.example/messages','//other.example','/settings/users','/messages?push=private']) {
    await sw.click({data:{path}})
  }
  await sw.click({data:{path:'/calls?filter=missed'}})
  assert.deepEqual(sw.opened,['/','/','/','/','/calls?filter=missed'])
})
