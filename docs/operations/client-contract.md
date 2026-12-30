# 客户端协商与 NAS 连接检测

网页、PWA 和已配对手机客户端都可以在登录后使用 `GET /api/v1/client/capabilities?api=1&require=runtime-sse`。使用现有网页会话或移动认证，跨站请求不能借此绕开权限。需要多项能力时重复 require，最多 24 项。接口不会返回号码、配对密钥或网络地址。

```json
{
  "api": 1,
  "revision": 1,
  "server_version": "example",
  "features": ["runtime-sse", "sms-sse", "line-permissions", "daily", "followups"],
  "line_permissions": {"line-example": 3},
  "transport": {"events": "sse", "call_media": "webrtc", "nkn_http_tunnel": false},
  "routes": {"bootstrap": "/api/v1/bootstrap", "runtime": "/api/v1/runtime/events", "messages": "/api/v1/messages/events"}
}
```

同一 api 主版本的新增字段和未知能力应忽略。旧服务器如返回 404，退回原 bootstrap 与会话接口，隐藏未确认的新功能。不要根据服务器版本字符串猜测权限。每次切换账号、恢复连接或权限变化后重新读取，禁止复用上个用户的数据。线路权限位为短信 1、通话 2、录音与留言 4、线路管理 8。示例中只允许短信与通话。未列出的线路无权访问。用户权限、服务能力和实时驻网状态分别判断，每次操作仍由服务端重新校验。

| 响应 | 客户端行为 |
|---|---|
| 400 invalid_argument | 修正参数 |
| 401 / 403 | 重新认证或刷新授权，隐藏已撤权的数据 |
| 406 unsupported_api / unsupported_feature | 协商受支持的版本或降级功能 |
| 409 | 刷新当前状态，核对版本或配对关系 |
| 429 | 等待后重试只读请求 |
| 超时或断线 | 重建订阅，核对结果，禁止自动重放短信和呼叫 |

## 配对 NAS 的连接路径

在「设置 → NAS 直连」选择「检测配对连接」。管理员接口 `POST /api/v1/settings/direct/probe` 只接受已配对设备的 id，发送固定探测请求。每台设备 10 秒内只接受一次。检测不会发短信、拨号或请求外部网站。

已有直连路径优先，建立连接时依次尝试可达的局域网、IPv6、IPv4。配对消息在直连不可用时可通过 NKN 转交，随后尝试允许转交的共同节点。收到配对端可验证的应答后才记录耗时。页面的最近传输与当前连接状态分别展示。时间含对端处理，不代表语音延迟。等待重连时不虚构延迟。旧版对端即使回复不支持新探测，也能证实应答路径。

该通道只承载已配对 NAS 的既有通信事件及固定探测。手机管理 API 使用 HTTPS，音频使用 WebRTC。NKN 在线不能证明登录页或语音媒体从外网可达。
