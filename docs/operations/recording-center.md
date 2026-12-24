# 录音中心 / Recording center

## 中文

原生 ARM64 飞牛可安装[本机中文识别服务](../../deploy/local-asr/README.md)，按需加载模型，服务仅监听回环地址。

- 在录音列表展开「按月归档」，按录音开始时间（缺失时使用创建时间）自动归入 UTC 月份。月份和号码或联系人可组合检索。归档是在线目录视图，不移动文件，不替代备份，也不改变原有保留策略。
- 在录音详情可切换 0.75×、1×、1.25×、1.5×、2×，拖动时间轴或用方向键定位。「查看波形」按需从同源录音计算双声道峰值。超过 15 分钟、超过 12 MiB、缺少长度或浏览器无法解码时保留普通进度条。
- 本机转写需要管理员权限、可播放的录音和已启用的加密存储。先确认已获得所需的录音与处理授权，再点击「本机转写」。仅处理当前片段，最大 24 MiB，60 秒超时。按通话与片段保存，重新转写成功后替换同一段。文本最多 12,000 字，和留言共用最近 30 条加密收件箱。搜索范围是收件箱中已关联录音片段的文本，独立于月份和号码筛选。删除原录音不会清空收件箱，原件删除后无法从搜索结果播放。
- 在 NasSimHub 服务环境中设置下面两项后重启服务。示例假定识别服务已在相同网络命名空间内运行。请使用可信的离线识别服务，确认它不会转发或保留音频。此功能不安装模型。

```dotenv
NASSIMHUB_LOCAL_ASR_URL=http://127.0.0.1:8080/v1
NASSIMHUB_AI_ASR_MODEL=whisper-1
```

仅接受回环 IP 字面量，可用 IPv6 的 [::1]。没有单独设置时只允许复用回环地址的 NASSIMHUB_AI_BASE_URL。服务须支持 POST /v1/audio/transcriptions，接收 multipart 表单中的 model 和 file（Ogg），返回 JSON 字段 text。录音页不会携带云端凭据、调用摘要模型、跟随重定向或改用远程服务。原有接听助手的服务设置单独生效。

## English

An optional [offline Chinese speech recognizer](../../deploy/local-asr/README.md) is available for native ARM64 deployments. It runs on loopback and loads the model on demand.

The catalog groups recordings by UTC start month, falling back to creation time. Combine a month with a contact or number. This is a virtual view, so files, retention rules and backups are unchanged.

In recording details, cycle playback from 0.75× to 2× and drag the timeline or use arrow keys. Show waveform computes peaks across channels on demand. The original timeline remains for clips longer than 15 minutes, larger than 12 MiB, without a content length or unsupported by the decoder.

Local transcription requires an administrator, a playable recording, encrypted storage and permission to process the recording. The limit is 24 MiB and 60 seconds per request. A successful retry replaces the same call segment. Search covers segment-linked transcripts in the encrypted inbox, independent of catalog filters. The inbox retains 30 recent entries including voicemail, with up to 12,000 characters per transcript. Removing audio does not clear inbox entries. Their links cannot play deleted files.

Run a trusted offline recognizer in the same network namespace, configure the environment above and restart NasSimHub. Check its retention and outbound network policy. Models are not installed automatically. Only literal loopback IPs are accepted. If the dedicated URL is absent, the existing AI base URL is eligible only on loopback. The example receives POST /v1/audio/transcriptions with multipart model and file (Ogg) and returns a JSON text field. Recording details never send cloud credentials, request summaries, follow redirects or fall back to a cloud provider. The existing call assistant has separate settings.
