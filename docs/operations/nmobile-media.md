# nMobile 附件与离线发送 / Attachments and outbox

## 使用

仅网关管理员可访问。所有管理员共用这台 NAS 的聊天身份和历史。先开启 NKN，在会话下方选择图片、文件或录制语音，检查收件人后再发送。录音需要 HTTPS 或 localhost、浏览器支持及麦克风权限。单段最长 30 秒，每条消息限一个 256 KiB 以内的附件。聊天附件合计最多 32 MiB 或 512 个。清空会话会同时删除本机对应附件和待发记录，已经交给网络的消息无法撤回。

附件要求双方都升级 NasSimHub。旧版本可继续收发文字，会忽略新附件类型。不要把单勾当成对方已收到。点击后才读取附件，支持预览 PNG、JPEG 和部分浏览器支持的 Opus、M4A 音频，其他文件以 .bin 保存。不要直接运行陌生人发来的文件。

浏览器必须能访问 NAS。启用 NKN 后，NAS 暂时连不上 NKN 时可保存最多 32 条待发消息，按原身份等待最多 24 小时，重启后继续。网络恢复后会尝试发送。已经交给 SDK 但结果不明的消息不会自动重发，以免重复。收件方离线时，向 NKN 请求的缓存时长为 24 小时，实际送达取决于网络。双勾仅代表收到对方网关回执，不代表已读。刷新或网络恢复后同步最近 500 条记录，优先保留待发消息。

## Operation

The administrator chat uses one shared identity and local history per gateway. Enable NKN, choose one file or record a voice clip, review the recipient, then send. Recording requires HTTPS or localhost, microphone permission and a supported browser. The limits are 30 seconds per recording, 256 KiB per file and 32 MiB or 512 files per gateway. Clearing a conversation removes local attachments and unsent entries. It cannot recall messages in flight.

Both gateways need the new NasSimHub media protocol. Older peers retain text support and ignore media. Preview is opt-in for PNG, JPEG and supported Opus or M4A audio. Other files download with a .bin suffix. Treat incoming files as untrusted.

The NAS must be reachable from the browser. While NKN is enabled but unavailable, the NAS persists up to 32 unsent entries for 24 hours, tied to the original identity. It resumes the queue after restart. Uncertain SDK sends are never automatically replayed. An NKN holding period of 24 hours is requested, without a delivery guarantee. A single tick reflects a successful send to the network. Double ticks indicate a peer acknowledgment, not a read receipt. The browser refreshes its 500-message window on reconnection, prioritizing pending entries.
