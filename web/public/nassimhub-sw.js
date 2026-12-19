// Only foreground application navigations use this network-only fallback.
// Never touch API requests, media, assets, external origins or background sync.
const appPath = /^\/(?:$|(?:login|contacts|messages|calls|recordings|traffic|sim-nodes|nmobile|links|sponsor|center|devices|network|communication|settings)(?:\/|$))/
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
