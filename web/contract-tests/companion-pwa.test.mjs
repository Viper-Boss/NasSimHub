import assert from 'node:assert/strict'
import test from 'node:test'
import { readFile } from 'node:fs/promises'
import { runInNewContext } from 'node:vm'

const read = path => readFile(new URL('../public/' + path, import.meta.url))
const worker = (await read('nassimhub-sw.js')).toString()
const origin = 'https://gateway.example'
function run(fetch) {
  let onFetch
  runInNewContext(worker, {
    URL, Response, fetch,
    self: {
      location: { origin },
      addEventListener(type, cb) { if (type === 'fetch') onFetch = cb }
    }
  })
  return (url, options = {}) => {
    let response
    onFetch({
      request: { url: new URL(url, origin).href, mode: 'navigate', destination: 'document', method: 'GET', ...options },
      respondWith(value) { response = value }
    })
    return response
  }
}

test('launcher opens the home screen with no query string and correctly sized local icons', async () => {
  const html = await readFile(new URL('../index.html', import.meta.url), 'utf8')
  assert.ok(html.includes('href="/manifest.json"'))
  const manifest = JSON.parse((await read('manifest.json')).toString())
  assert.equal(manifest.start_url, '/')
  assert.equal(manifest.display, 'standalone')
  assert.deepEqual(manifest.shortcuts.map(item=>item.url),['/messages','/calls?filter=missed','/center/followups'])
  assert.ok(manifest.icons.some(icon => icon.purpose === 'maskable'))
  assert.ok(manifest.icons.some(icon => icon.sizes === '192x192'))
  assert.ok(manifest.icons.some(icon => icon.sizes === '512x512'))
  for (const icon of manifest.icons) {
    const image = await read(icon.src.slice(1))
    assert.equal(image.readUInt32BE(16) + 'x' + image.readUInt32BE(20), icon.sizes)
  }
})
test('leaves APIs, other origins, fetch requests and non-GET requests alone', () => {
  const route = run(() => { throw new Error('unexpected interception') })
  for (const path of ['/api', '/api/v1/mobile/enrollment', '/api/v1/messages', '/assets/x.js', '/modemdeck-build.json', 'https://other.example/']) {
    assert.equal(route(path), undefined)
  }
  assert.equal(route('/contacts', { method: 'POST' }), undefined)
  assert.equal(route('/', { mode: 'cors' }), undefined)
  assert.equal(route('/', { destination: 'iframe' }), undefined)
})
test('never puts data in Cache Storage, keeps HTTP errors, and shows a generic fallback only on network failure', async () => {
  const unauthorized = new Response('unauthorized', {status: 401})
  const online = run(async (_, options) => { assert.equal(options.cache, 'no-store'); return unauthorized })
  assert.equal(await online('/'), unauthorized)
  const offline = run(async () => { throw new Error('do not expose this detail') })
  const failure = await offline('/messages/private-id?key=secret')
  assert.equal(failure.status, 503)
  assert.equal(failure.headers.get('Cache-Control'), 'no-store')
  const html = await failure.text()
  assert.doesNotMatch(html, /private-id|secret|do not expose|script\b/)
  assert.match(html, /href="\/"/)
  assert.doesNotMatch(worker, /cache[sS]\.|indexedDB|localStorage|sessionStorage/)
})
