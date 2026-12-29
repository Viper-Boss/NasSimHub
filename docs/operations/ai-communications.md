# AI 通信助理 · 配置与验收

网页入口为「通知中心 → AI 助理与日报」，也可以登录后打开 `/assistant`。本轮涉及路线图 #99 的 23–32 项。新账号没有授权线路。服务不可用时普通收发和人工接听仍可使用。

## 先在本机试用

1. 使用 HTTPS 登录。管理员填写兼容 OpenAI 的基础地址、模型 ID 和每账号每日翻译上限，例如本机模型的 `http://127.0.0.1:11434/v1`。回环地址指向 NAS 服务进程所在的网络命名空间。保存后点「测试已保存的服务」，测试只发送固定短句。成功仅证明模型有响应。
2. 每个账号分别勾选自己的线路。默认不授权外部翻译。外部地址须为 HTTPS，连接使用校验过的公网地址，不接受跳转和代理。改动服务会使原来的外部授权失效。改变地址不会把旧密钥带到新服务。密钥由 NAS 设置密钥加密，读取设置只返回是否已设置。
3. 在短信中选择本地分类与摘要。规则覆盖银行、账单、消费、快递、营销、验证码及疑似诈骗。原文和人工更正留在此标签页内存，关闭后恢复默认分类。账单和日期需要核对原文，风险提示不会自动付款、访问链接或转发。
4. 定时日报用所选时区计算，每分钟检查一次，静默期结束后补生成最近一期。它统计过去 24 小时内授权线路的服务和风险短信、未接及本人信箱中的有效留言。只有管理员能看到近期系统及设备告警数量。通知中心只显示入口，数据库仅保留最新一份加密报告。手动查看不覆盖定时报告。
5. 短信、语音留言和录音转写可选择十种目标语言，译文仅在当前页面显示。语音留言需先在本机转文字。过滤器拒绝验证码关键词、连续数字等疑似凭据，外部文本还会遮盖数字、常见网址与邮箱，逐次确认后才发送。过滤器无法辨认所有人名、地址和自然语言中的秘密。敏感业务请仅使用本机服务。站外留存期限由服务商决定。失败不自动重发。翻译额度按 UTC 日期计数，发起后即占一次，失败也计入。

## 语音与接听

- [电话助理与骚扰识别](call-assistant.md) 包含身份提示、等待条件、人工接管、第三方查询和白名单。默认不启用第三方查询。
- 配置 `NASSIMHUB_LOCAL_ASR_URL` 指向本机服务基础地址。接口为 `POST /audio/transcriptions`，支持随附的 Vosk 适配器及兼容 Whisper 的服务。Whisper 可设置 `NASSIMHUB_AI_ASR_FORMAT=verbose_json` 请求分段时间戳。服务未给时间戳时不推算。
- 在录音中心选择原记录，提交本机任务，检查进度、来意、联系人、事项和日期，核对原文后手动创建提醒。支持取消和重试。重启后未完成任务需手动重新提交。结果按账号加密，删除原录音后不可从录音列表访问，仍需清除助理数据才能主动清除残留转写。
- 撤销线路会清理该线路的助理录音转写与代接留言。撤销全部时保留原始通信记录、普通语音信箱、网关服务配置及当日用量。请在发起外部请求前决定是否授权，已发送的内容无法从服务商处召回。

## 本地复验

```sh
go test -race ./internal/httpapi ./internal/store ./internal/platform/database
(cd deploy/local-asr && python3 -m unittest test_asr)
(cd web && npm run typecheck && npm run typecheck:sidecar && npm run lint && npm run test:contracts && npm run test:runtime && npm run build)
```

HTTP 测试使用独立数据库、回环模拟服务和合成内容。检查跨用户读取、敏感内容拦截、日额度、切换服务重新授权、静默时段、取消与删除。语音模型准确率、真实电话助理接管、外部服务质量和 NAS 性能需单独验收。

## English

Open **Notifications → AI and daily report**. Configure an OpenAI-compatible translation endpoint and test it with a fixed message. Each account opts into individual lines. Cloud translation requires explicit consent and per-request confirmation. Changing providers invalidates consent. Numeric secrets and code-like text are blocked. Names may remain. Keep sensitive workflows local.

Audio processing uses loopback services only. Set `NASSIMHUB_LOCAL_ASR_URL` for transcription and `NASSIMHUB_LOCAL_TTS_URL` for assistant greetings. Review transcripts before creating reminders. The latest daily report contains counts and is available in Notifications. Revoking consent removes derived transcripts and assistant messages while preserving original communications. Local simulations do not verify carrier service or real-world model quality.
