# 导出脱敏诊断 / Redacted diagnostics

如需先检查内容，选择「预览脱敏内容」。此时尚未下载文件。「下载当前预览」使用原样显示的 JSON，不会重新采集。关闭预览后可重新获取。

Use **Preview redacted data** to inspect the report first. **Save preview** downloads the displayed JSON without collecting another snapshot. Close the preview to collect a fresh one.

打开「设备 → 诊断」，点击运行状态下的 **导出脱敏诊断**。浏览器只向已登录的 NAS 重新读取诊断快照及最近 500 条日志，不受当前日志筛选条件影响。浏览器在本机生成 `nassimhub-diagnostics.json`，不会自动分享或上传。请在发给他人前检查文件。

- `runtime` 表示服务是否可用、线路状态、信号区间和当前通话状态。临时序号 `slot` 仅在同一份报告中对应线路和通话，不能跨报告识别设备。信号区间按百分比划分，低于 25 为 weak，25 至不足 60 为 fair，60 及以上为 good。缺失或超范围时显示 unknown。
- `logs.by_component` 按预设组件统计警告和错误数量。未识别的组件合计到 unknown。没有警告或错误时统计为空。若 `truncated` 为 true，统计未覆盖全部历史。
- 导出仅使用固定字段，排除号码、SIM 与硬件标识、地址、密钥、时间戳、短信、录音、日志正文和错误详情。不会读取短信收件箱或录音库。报告依然可看出当前线路数量、漫游和通话状态。
- 一个数据源不可用时，相应部分显示 null，不使用旧快照。未登录、权限不足或两项均失败时，不下载文件。日志工具栏里的「下载日志」单独保留明细，可能包含设备和地址信息，不适合直接分享。

Open **Devices → Diagnostics → Export redacted report**. The browser requests a fresh snapshot and up to 500 recent log entries from the signed-in NAS, independent of the log filters. It builds `nassimhub-diagnostics.json` locally. The file is never shared automatically. Review it before sending it to anyone.

- `runtime` records service availability, line health, signal bands and current call state. A `slot` links a call to a line only within this report. Signal quality under 25% is weak, 25–59% is fair, 60–100% is good and other values are unknown.
- `logs.by_component` counts warnings and errors by predefined component. Unrecognized components share the unknown bucket. An empty map means the sample contained no warnings or errors. A true `truncated` flag means some history is missing.
- The report omits phone numbers, SIM and hardware IDs, addresses, keys, timestamps, messages, recordings, log text and raw errors. It does not query the SMS inbox or recording library. Line count, roaming and active call status remain visible.
- An unavailable source appears as null, with no stale fallback. Unauthorized access or failure of both sources prevents a download. The separate **Download logs** control may include device and address details and is unsuitable for direct sharing.
