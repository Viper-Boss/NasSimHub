import assert from 'node:assert/strict'
import test from 'node:test'
import { destinationURL } from '../src/components/settings/forwardingDestination.ts'

test('robot credentials expand to the correct provider and full URLs retain their destination', () => {
  for (const [kind, url] of [
    ['dingtalk', 'https://oapi.dingtalk.com/robot/send?access_token=example'],
    ['wecom', 'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=example'],
    ['feishu', 'https://open.feishu.cn/open-apis/bot/v2/hook/example']
  ]) {
    assert.equal(destinationURL(kind, 'example'), url)
    assert.equal(destinationURL(kind, url), url)
    assert.equal(destinationURL(kind, 'https://example.invalid/path?access_token=example'), null)
  }
})

test('custom webhooks and existing proxy endpoints round-trip without credential extraction', () => {
  const saved = 'https://example.invalid/proxy?key=example'
  assert.equal(destinationURL('webhook', saved), saved)
  assert.equal(destinationURL('wecom', saved, saved), saved)
  assert.equal(destinationURL('wecom', saved + '2', saved), null)
  for (const url of ['token', 'http://example.invalid', 'https://u:p@example.invalid/', saved + '#fragment']) {
    assert.equal(destinationURL('webhook', url), null)
  }
})
