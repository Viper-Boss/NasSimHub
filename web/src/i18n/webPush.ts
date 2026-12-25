const zh = {
  heading: '后台通知',
  intro: '关掉网页也能收到新短信和未接来电，不用装 App。',
  on: '已开启', off: '未开启',
  enable: '开启后台通知', enabling: '正在开启…', disable: '关闭', test: '发送测试', testing: '正在发送…',
  content: '在通知里显示号码和内容', contentHint: '关闭后只提示“新短信”或“未接来电”，适合会被别人看到的锁屏。',
  insecure: '当前地址不支持。请用证书受信任的 HTTPS 地址打开网关。',
  workerFailed: '浏览器不信任网关的证书，无法开启。请换用证书受信任的 HTTPS 地址。',
  homeScreen: 'iPhone 和 iPad 需要先把网关添加到主屏幕，再从主屏幕打开这里开启（iOS 16.4 及以上）。',
  unsupported: '这个浏览器不支持后台通知。',
  denied: '通知权限已被拒绝。请在浏览器的网站设置里允许通知，再回来开启。',
  dismissed: '没有获得通知权限，后台通知未开启。',
  subscribeFailed: '浏览器连不上它的推送服务，未能开启。Chrome 使用谷歌的服务，国内网络通常连不上，可以换用 Edge（Windows）或 Firefox，或在能访问谷歌的网络下再试。',
  unsupportedService: '网关不支持这个浏览器的推送服务，未能开启。',
  failed: '操作未完成，请检查网络后重试。',
  accepted: '推送服务已接收，通知马上就到。没看到的话，请检查系统的通知设置和勿扰模式。',
  unreachable: 'NAS 连不上这个浏览器的推送服务。Chrome 使用谷歌的服务，国内网络需要给 NAS 配置代理（MODEMDECK_WEB_PUSH_PROXY）。',
  gone: '浏览器的订阅已失效，请重新开启。',
  rejected: '推送服务拒绝了这条通知。请确认 NAS 的系统时间正确，然后关闭再重新开启。',
  tooSoon: '刚发送过测试，请等几秒再试。',
  notes: [
    '只对当前浏览器生效，每台设备要分别开启。退出登录或登录过期后自动停止，请至少每 30 天打开一次网页。',
    '通知经浏览器厂商的服务器转送，内容全程加密，厂商看不到短信。',
    '开启本机免打扰后，该时段的通知静音显示。未打开“转发”的 RustSimHub 设备，短信不会推送。'
  ]
}
const en: typeof zh = {
  heading: 'Background notifications',
  intro: 'Get new messages and missed calls with this page closed. No app needed.',
  on: 'On', off: 'Off',
  enable: 'Turn on', enabling: 'Turning on…', disable: 'Turn off', test: 'Send a test', testing: 'Sending…',
  content: 'Show numbers and text in notifications', contentHint: 'When off, notifications only say “New message” or “Missed call”. Useful if others can see your lock screen.',
  insecure: 'Unavailable at this address. Open the gateway over HTTPS with a trusted certificate.',
  workerFailed: 'This browser does not trust the gateway certificate. Use an HTTPS address with a trusted certificate.',
  homeScreen: 'On iPhone and iPad, add the gateway to your Home Screen first, then open it from there (iOS 16.4 or later).',
  unsupported: 'This browser does not support background notifications.',
  denied: 'Notifications are blocked. Allow them in the browser’s site settings, then come back.',
  dismissed: 'Notification permission was not granted, so nothing was turned on.',
  subscribeFailed: 'This browser could not reach its push service. Chrome uses Google’s, which some networks block. Try another network, Edge on Windows, or Firefox.',
  unsupportedService: 'The gateway does not support this browser’s push service.',
  failed: 'That did not finish. Check the connection and try again.',
  accepted: 'The push service accepted it; the notification should appear now. If not, check system notification settings and Do Not Disturb.',
  unreachable: 'The NAS cannot reach this browser’s push service. Chrome uses Google’s; where it is blocked, set a proxy for the NAS (MODEMDECK_WEB_PUSH_PROXY).',
  gone: 'This browser’s subscription has expired. Turn it on again.',
  rejected: 'The push service refused the notification. Check the NAS clock, then turn this off and on again.',
  tooSoon: 'A test was just sent. Wait a few seconds.',
  notes: [
    'Applies to this browser only; turn it on separately on each device. It stops when you sign out or your sign-in expires, so open the page at least every 30 days.',
    'Notifications travel through the browser vendor’s servers, encrypted end to end. The vendor cannot read your messages.',
    'During this browser’s quiet hours they arrive silently. Messages from RustSimHub devices without forwarding enabled are not pushed.'
  ]
}
export const webPushLabels = (locale: string) => locale.startsWith('zh') ? zh : en
