# nMobile 附件与离线发送 / Attachments and outbox

## 使用

仅网关管理员可访问。所有管理员共用这台 NAS 的聊天身份和历史。先开启 NKN，在会话下方选择图片、文件或录制语音，检查收件人后再发送。录音需要 HTTPS 或 localhost、浏览器支持及麦克风权限。单段最长 30 秒，每条消息限一个 256 KiB 以内的附件。聊天附件合计最多 32 MiB 或 512 个。清空会话会同时删除本机对应附件和待发记录，已经交给网络的消息无法撤回。

附件要求双方都升级 NasSimHub。旧版本可继续收发文字，会忽略新附件类型。不要把单勾当成对方已收到。点击后才读取附件，支持预览 PNG、JPEG 和部分浏览器支持的 Opus、M4A 音频，其他文件以 .bin 保存。不要直接运行陌生人发来的文件。

浏览器必须能访问 NAS。启用 NKN 后，NAS 暂时连不上 NKN 时可保存最多 32 条待发消息，按原身份等待最多 24 小时，重启后继续。网络恢复后会尝试发送。已经交给 SDK 但结果不明的消息不会自动重发，以免重复。收件方离线时，向 NKN 请求的缓存时长为 24 小时，实际送达取决于网络。双勾仅代表收到对方网关回执，不代表已读。刷新或网络恢复后同步最近 500 条记录，优先保留待发消息。

## 草稿、置顶和通知

使用安全管理连接时，每个管理员可在 NAS 上加密保存最多 32 个会话的文字草稿和置顶状态，每份草稿最多 2000 字节。文字引用会一起保存。文件和录音只在当前输入框临时保留，切换会话前请先处理。没有安全连接、存储不可用或多个窗口同时修改时会提示未同步。请先自行保留当前文字，再重新进入会话核对。关闭标签页前刚输入的内容可能来不及保存。

管理员通知中心显示最近 20 条收到的聊天提醒，隐藏对方地址、正文和附件名。点击后在最近消息中定位。读取通知不代表向对方发送已读回执。新保存的附件在下载和出队前均检查大小和 SHA-256 摘要。老版本无摘要的附件仍执行原大小检查。NKN 传输使用加密会话。NAS 的聊天历史及附件仍为本地私有目录中的文件，请妥善保护 NAS 数据目录。

## Operation

The administrator chat uses one shared identity and local history per gateway. Enable NKN, choose one file or record a voice clip, review the recipient, then send. Recording requires HTTPS or localhost, microphone permission and a supported browser. The limits are 30 seconds per recording, 256 KiB per file and 32 MiB or 512 files per gateway. Clearing a conversation removes local attachments and unsent entries. It cannot recall messages in flight.

Both gateways need the new NasSimHub media protocol. Older peers retain text support and ignore media. Preview is opt-in for PNG, JPEG and supported Opus or M4A audio. Other files download with a .bin suffix. Treat incoming files as untrusted.

The NAS must be reachable from the browser. While NKN is enabled but unavailable, the NAS persists up to 32 unsent entries for 24 hours, tied to the original identity. It resumes the queue after restart. Uncertain SDK sends are never automatically replayed. An NKN holding period of 24 hours is requested, without a delivery guarantee. A single tick reflects a successful send to the network. Double ticks indicate a peer acknowledgment, not a read receipt. The browser refreshes its 500-message window on reconnection, prioritizing pending entries.

## Drafts, pins and notifications

Over a secure management connection, up to 32 threads of text drafts and pins are encrypted on the NAS per administrator. Drafts include quotes and are limited to 2,000 bytes each. Unsent media remains in the current composer only. Save conflicts are reported without replacing another window's changes. Preserve unsynced text before leaving. Closing a tab immediately after typing may interrupt a pending save.

The administrator notification center lists up to 20 incoming chats without peer names, text or file names. Reading a notification does not send a read receipt. The NAS verifies size and SHA-256 for newly saved attachments before dispatch or download. Older files retain size checks. NKN transport is encrypted. Protect the local NAS data directory containing chat history and private media files.
