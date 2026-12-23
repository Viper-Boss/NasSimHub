import { readFile, readdir } from 'node:fs/promises'
import { gzipSync } from 'node:zlib'

const kibibyte = 1024
const limits = {
  initialRequests: 12,
  // 2026-09-09: 230 -> 240, dashboard task-manager panel grew (temperature
  // sparkline + percent load stats); still far below any real perf cliff.
  // 2026-09-10: 240 -> 246, browser call media now recovers a broken WebRTC
  // transport by renegotiating with the same owner token (r76); the measured
  // worst case is 240.2 KiB, and the extra headroom keeps this guard from
  // tripping on the next small change that also lands in the startup shell.
  // 2026-09-12: 246 -> 248, the DHT mesh card joined the dashboard shell
  // beside the network globe (Claude's 00:52 patch); measured worst case is
  // 246.0 KiB, twenty bytes under the old line.
  // 2026-09-23: 248 -> 240. Every icon used to ship in the startup shell: all
  // of them landed in one shared `icons` chunk, because @lucide/vue's entry
  // re-exports every icon and the shell imports icons through it, which puts
  // the whole barrel in the startup graph. scripts/lucide-direct-imports.mjs
  // now imports each icon from its own file, and the `icons` group takes only
  // the ones the shell draws (1.4 KiB); the rest wait in `icons-lazy` for the
  // first lazily loaded view. Measured 235.8 KiB, down from 247.0. Lowered
  // rather than left at 248 so the reclaimed space is not spent silently.
  // 2026-12-21: 240 -> 242, call-disconnect recovery adds sanitized
  // recovery diagnostics, monotonic attempt fencing, and Chinese recovery
  // status labels (origin/main sat at 240.0 KiB; measured 241.6 KiB with
  // call-media split out and largest JS down to 77.1 KiB).
  // Dependency refresh: Vue, i18n and icons together measured 242.7 KiB.
  // Shared carrier and international number labels add about 1.2 KiB to
  // startup. Retain the request and individual asset limits.
  initialGzip: 245 * kibibyte,
  javascriptGzip: 100 * kibibyte,
  stylesheetGzip: 20 * kibibyte
}

const distURL = new URL('../dist/', import.meta.url)
const assetsURL = new URL('assets/', distURL)

function formatKibibytes(bytes) {
  return `${(bytes / kibibyte).toFixed(1)} KiB`
}

async function compressedSize(url) {
  return gzipSync(await readFile(url)).byteLength
}

const assetNames = await readdir(assetsURL)
const measuredAssets = await Promise.all(
  assetNames
    .filter(name => /\.(?:css|js)$/.test(name))
    .map(async name => ({
      name,
      type: name.endsWith('.css') ? 'css' : 'js',
      gzip: await compressedSize(new URL(name, assetsURL))
    }))
)

const indexHTML = await readFile(new URL('index.html', distURL), 'utf8')
const initialPaths = [
  ...indexHTML.matchAll(/(?:src|href)="([^"]+\.(?:css|js))"/g)
].map(match => match[1])
const uniqueInitialPaths = [...new Set(initialPaths)]
const initialGzip = (
  await Promise.all(
    uniqueInitialPaths.map(path => compressedSize(new URL(`.${path}`, distURL)))
  )
).reduce((total, bytes) => total + bytes, 0)

const lazyLocalePrefixes = [
  'de-DE',
  'es-ES',
  'fr-FR',
  'ja-JP',
  'pt-BR',
  'vi-VN',
  'zh-CN',
  'zh-TW'
]
const largestStartupLocale = measuredAssets
  .filter(
    asset =>
      asset.type === 'js' &&
      lazyLocalePrefixes.some(prefix => asset.name.startsWith(`${prefix}-`))
  )
  .sort((left, right) => right.gzip - left.gzip)[0]
const startupRequests = uniqueInitialPaths.length + (largestStartupLocale ? 1 : 0)
const startupGzip = initialGzip + (largestStartupLocale?.gzip || 0)

const largestJavaScript = measuredAssets
  .filter(asset => asset.type === 'js')
  .sort((left, right) => right.gzip - left.gzip)[0]
const largestStylesheet = measuredAssets
  .filter(asset => asset.type === 'css')
  .sort((left, right) => right.gzip - left.gzip)[0]

const violations = []
if (startupRequests > limits.initialRequests) {
  violations.push(
    `startup needs ${startupRequests} JS/CSS assets including one locale (limit ${limits.initialRequests})`
  )
}
if (startupGzip > limits.initialGzip) {
  violations.push(
    `worst-case startup JS/CSS is ${formatKibibytes(startupGzip)} gzip (limit ${formatKibibytes(limits.initialGzip)})`
  )
}
if (largestJavaScript && largestJavaScript.gzip > limits.javascriptGzip) {
  violations.push(
    `${largestJavaScript.name} is ${formatKibibytes(largestJavaScript.gzip)} gzip (JS limit ${formatKibibytes(limits.javascriptGzip)})`
  )
}
if (largestStylesheet && largestStylesheet.gzip > limits.stylesheetGzip) {
  violations.push(
    `${largestStylesheet.name} is ${formatKibibytes(largestStylesheet.gzip)} gzip (CSS limit ${formatKibibytes(limits.stylesheetGzip)})`
  )
}

console.log(
  `bundle budget: ${uniqueInitialPaths.length} shell assets, ${formatKibibytes(initialGzip)} gzip; ` +
    `${startupRequests} assets and ${formatKibibytes(startupGzip)} gzip with the largest startup locale; ` +
    `largest JS ${formatKibibytes(largestJavaScript?.gzip || 0)}, ` +
    `largest CSS ${formatKibibytes(largestStylesheet?.gzip || 0)}`
)

if (violations.length > 0) {
  throw new Error(`Bundle budget exceeded:\n- ${violations.join('\n- ')}`)
}
