import test from 'node:test'
import assert from 'node:assert/strict'

import { textOf } from './support/render-sfc.mjs'

test('textOf strips HTML comments and tags without leaving partial comment markers', () => {
  assert.equal(textOf('<div><!-- hidden -->hello<span>world</span></div>'), 'hello world')
  assert.equal(textOf('a<!--<!-- nested -->b-->c'), 'ab-->c')
  assert.equal(textOf('a<!<!---->--b-->c'), 'a --b-->c')
  assert.equal(textOf('a<!<!---->--b-->c').includes('<!--'), false)
  assert.equal(textOf('before<!--unterminated comment'), 'before')
  assert.equal(textOf('before<div class="unterminated'), 'before')
})

test('textOf decodes HTML entities in a single pass without double-unescaping', () => {
  assert.equal(textOf('&amp;lt;script&amp;gt;'), '&lt;script&gt;')
  assert.equal(textOf('&amp;amp;'), '&amp;')
  assert.equal(textOf('&lt;b&gt;&quot;hi&quot; &#39;ok&#39;&lt;/b&gt;'), '<b>"hi" \'ok\'</b>')
})
