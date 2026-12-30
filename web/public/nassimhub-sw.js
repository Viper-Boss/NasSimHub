// Background notifications, plus a network-only fallback page.
// The gateway encrypts every notification for this browser. Nothing is stored.
self.addEventListener('install', () => self.skipWaiting())
self.addEventListener('activate', event => event.waitUntil(self.clients.claim()))

self.addEventListener('push', event => event.waitUntil(showPush(event.data)))
async function showPush(data) {
  let message = {}
  try { message = data.json() ?? {} } catch { /* A notification must still be shown. */ }
  const zh = message.language ? message.language === 'zh' : navigator.language.startsWith('zh')
  const label = message.kind === 'voicemail'
    ? (zh ? '收到一条语音留言' : 'New voicemail')
    : message.kind === 'reminder'
    ? (zh ? '通信待办已到期' : 'Follow-up due')
    : message.kind === 'missed'
    ? (zh ? '未接来电' : 'Missed call')
    : message.kind === 'test'
      ? (zh ? '后台通知已开通' : 'Background notifications work')
      : (zh ? '新短信' : 'New message')
  const hint = message.kind === 'test'
    ? (zh ? '关闭网页后也能收到新短信和未接来电。' : 'New messages and missed calls arrive even when this page is closed.')
    : (zh ? '点按打开 NasSimHub 查看' : 'Open NasSimHub to view it')
  const from = message.kind === 'reminder' || message.kind === 'voicemail' ? '' : [message.from, message.line].filter(Boolean).join(' · ')
  // An open page already alerted with the same tag; replace it quietly.
  // Always show something: browsers withdraw permission from silent pushes.
  const pages = await self.clients.matchAll({ type: 'window', includeUncontrolled: true })
  const watching = message.kind !== 'test' && pages.some(page => page.visibilityState === 'visible')
  await self.registration.showNotification(from || label, {
    body: from ? message.body || label : hint,
    tag: message.tag || 'nassimhub',
    icon: '/pwa-icon-192.png',
    lang: zh ? 'zh-CN' : 'en',
    silent: Boolean(message.silent || watching),
    timestamp: message.at || Date.now(),
    data: {
      path: message.kind === 'voicemail' ? '/calls?voicemail=1' : message.kind === 'reminder' ? '/center/followups' : message.remote ? '/network/direct' : message.kind === 'missed'
        ? '/calls?filter=missed'
        : /^[a-f0-9]{16}$/.test(message.thread) ? '/messages?push=' + message.thread
          : message.kind === 'test' ? '/center/companion' : '/messages'
    }
  })
}

self.addEventListener('notificationclick', event => {
  event.notification.close()
  event.waitUntil(openPage(event.notification))
})
async function openPage({ tag, data }) {
  // Notification data can come from an older worker. Accept only routes
  // with no private identifiers beyond the gateway's opaque thread reference.
  const path = typeof data?.path === 'string' && /^\/(?:calls(?:\?(?:voicemail=1|filter=missed))?|messages(?:\?push=[a-f0-9]{16})?|center\/(?:followups|companion|fleet)|network\/direct)$/.test(data.path)
    ? data.path : '/'
  const pages = await self.clients.matchAll({ type: 'window', includeUncontrolled: true })
  // Never reload an open page: it may be carrying a call.
  for (const page of [...pages].sort((a,b) => Number(b.visibilityState === 'visible') - Number(a.visibilityState === 'visible'))) {
    try {
      if (page.url) {
        const url = new URL(page.url)
        if (url.origin !== self.location.origin || !appPath.test(url.pathname)) continue
      }
      await page.focus()
      page.postMessage({ type: 'nassimhub-open', path, tag })
      return
    } catch { /* The tab may have closed while the user tapped. */ }
  }
  return self.clients.openWindow(path)
}

// Only foreground application navigations use the network-only fallback.
// Never touch API requests, media, assets, external origins or background sync.
const appPath = /^\/(?:$|(?:login|contacts|messages|calls|recordings|assistant|traffic|sim-nodes|nmobile|links|center|devices|network|communication|settings)(?:\/|$))/
self.addEventListener('fetch', event => {
  const request = event.request
  if (request.method !== 'GET' || request.mode !== 'navigate' || request.destination !== 'document') return
  const url = new URL(request.url)
  if (url.origin !== self.location.origin || !appPath.test(url.pathname)) return
  event.respondWith(fetch(request, { cache: 'no-store' }).catch(() => new Response(
    `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover">
<title>网关暂时无法访问 · NasSimHub</title>
<style>
body{margin:0;min-height:100vh;display:grid;place-items:center;color:#edf6ff;background:#090f1c;font:16px/1.65 system-ui,sans-serif}
main{max-width:26rem;padding:28px}small{color:#7df4f6}h1{font-size:1.5rem;margin:12px 0}p{color:#afc2de}
a{display:inline-block;padding:10px 20px;border-radius:12px;text-decoration:none;background:#7dd9ff;color:#091728;font-weight:bold}
</style></head><body><main><small>NAS 猫窝 · NasSimHub</small>
<h1>暂时无法连接网关</h1><p>请检查手机网络和网关状态。如果网关只允许内网访问，请先连接家庭网络。</p>
<p>离线时不显示通信记录。网络恢复后，请重新打开首页。</p><a href="/">重试连接</a>
</main></body></html>`, {
      status: 503,
      headers: {
        'Content-Type': 'text/html; charset=utf-8',
        'Content-Security-Policy': "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'",
        'Referrer-Policy': 'no-referrer',
        'Cache-Control': 'no-store'
      }
    }
  )))
})
