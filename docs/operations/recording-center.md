# 录音中心 / Recording center

## 中文

原生 ARM64 飞牛可安装[本机中文识别服务](../../deploy/local-asr/README.md)，按需加载模型，服务仅监听回环地址。

- 在录音列表展开「按月归档」，按录音开始时间（缺失时使用创建时间）自动归入 UTC 月份。月份和号码或联系人可组合检索。归档是在线目录视图，不移动文件，不替代备份，也不改变原有保留策略。
- 在录音详情可切换 0.75×、1×、1.25×、1.5×、2×，拖动时间轴或用方向键定位。「查看波形」按需从同源录音计算双声道峰值。超过 15 分钟、超过 12 MiB、缺少长度或浏览器无法解码时保留普通进度条。
- 使用 HTTPS 登录，在「AI 助理」授权当前账号可访问的线路。需要启用加密存储。确认有权处理该录音后，在可播放的录音详情点击「本机转写」。单段最大 24 MiB，本机识别请求超时 60 秒。原有管理面板转写入口改为打开录音中心，旧上传 API 返回 410。
- 每个账号最多有 8 个活动任务，NAS 合计最多 24 个，按提交次序串行处理。在「按月归档」查看本账号队列和搜索转写。进度表示排队、读取、识别、保存四个阶段。失败可手动重试，成功后替换同一段。关闭网页不影响任务，服务重启后需要重新提交未完成任务。
- 每个账号加密保存最近 30 段，每段最多 12,000 字。删除转写会取消本段未完成任务，不删除录音和待办。撤销 AI 线路授权时清除对应转写。原录音被删后，转写不再可读，加密副本保留至轮换、撤权或删除该账号 AI 数据。旧版管理员收件箱记录仍由原入口单独管理。
- 有效分段时间戳可点击定位播放。摘要从原文摘录来意、可能的事项和时间，通话对象来自联系人或通话记录。相对时间原样保留。请先核对原文，再为原通话选择提醒时间。同一通话只保留一个个人提醒，提醒不复制录音或转写。
- 在 NasSimHub 服务环境中设置下面两项后重启服务。示例假定识别服务已在相同网络命名空间内运行。请使用可信的离线识别服务，确认它不会转发或保留音频。此功能不安装模型。

```dotenv
NASSIMHUB_LOCAL_ASR_URL=http://127.0.0.1:8080/v1
NASSIMHUB_AI_ASR_MODEL=whisper-1
```

兼容 Whisper 的本机服务可另外设置 `NASSIMHUB_AI_ASR_FORMAT=verbose_json` 请求分段时间戳。配套 Vosk 服务保持默认 json。仅接受回环 IP 字面量，可用 IPv6 的 [::1]。没有单独设置时只允许复用回环地址的 NASSIMHUB_AI_BASE_URL。服务须支持 POST /v1/audio/transcriptions，接收 multipart 表单中的 model 和 file（Ogg），返回 JSON 字段 text。录音页不会携带云端凭据、调用摘要模型、跟随重定向或改用远程服务。原有接听助手的服务设置单独生效。

## English

An optional [offline Chinese speech recognizer](../../deploy/local-asr/README.md) is available for native ARM64 deployments. It runs on loopback and loads the model on demand.

The catalog groups recordings by UTC start month, falling back to creation time. Combine a month with a contact or number. This is a virtual view, so files, retention rules and backups are unchanged.

In recording details, cycle playback from 0.75× to 2× and drag the timeline or use arrow keys. Show waveform computes peaks across channels on demand. The original timeline remains for clips longer than 15 minutes, larger than 12 MiB, without a content length or unsupported by the decoder.

Sign in over HTTPS, authorize your line in AI assistant and confirm your permission to process the recording. Encrypted storage and playable audio are required. The previous upload endpoint returns 410. Each segment is limited to 24 MiB and each local ASR request to 60 seconds. A local Whisper-compatible server can use `NASSIMHUB_AI_ASR_FORMAT=verbose_json` for segment timestamps. Keep the default json for the bundled Vosk service.

The serial queue holds up to 8 active jobs per account and 24 total. Expand the archive to see progress and search transcripts. Jobs survive closing the browser. Submit interrupted jobs again after a service restart. A successful retry replaces the previous transcript. The latest 30 segments per account are encrypted, up to 12,000 characters each. Removing the source hides its transcript. The encrypted copy remains until rotation, revocation or deletion of the account's AI data. Legacy administrator inbox records stay separate.

Review the extractive summary against the original transcript. Contact information comes from the call or address book. Choose the reminder time yourself. One reminder per account and call links back to the call without copying its transcript.

Run a trusted offline recognizer in the same network namespace, configure the environment above and restart NasSimHub. Check its retention and outbound network policy. Models are not installed automatically. Only literal loopback IPs are accepted. If the dedicated URL is absent, the existing AI base URL is eligible only on loopback. The example receives POST /v1/audio/transcriptions with multipart model and file (Ogg) and returns a JSON text field. Recording details never send cloud credentials, request summaries, follow redirects or fall back to a cloud provider. The existing call assistant has separate settings.
