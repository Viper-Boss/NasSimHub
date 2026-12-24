# NAS 备份与恢复演练指南

在不同 NAS 间传输前，先按[加密迁移与定期演练](nas-migration.md)封装归档。迁移命令会单独清理旧设备授权，下面原始快照的凭据范围不代表目标 NAS 会继承它们。

## 1. 备份机制与范围

- **一致性快照**：复用 SQLite `VACUUM INTO ?`（[hub_backup.go](../../internal/store/hub_backup.go)）生成包含已提交 WAL 数据的单一一致副本。
- **备份内容**：
  - `modemdeck.db`：联系人（`contacts` / `contact_phones`）、短信（`sms` / `sms_contacts`）、通话记录（`call_history`）、录音索引（`modemdeck_call_recordings`）与必要系统/线路设置。
  - `homesim/*.json`：转发设置、策略、限额、来电过滤、资产与收件箱配置（不包含在途/挂起发送队列）。
  - `recordings/**/*.ogg`（启用“包含录音”时）：实际音频文件。
  - `manifest.json`：格式版本（`format_version` / `min_supported_version`）、逐文件 SHA-256、表计数以及 `recording_index_count` / `recording_files_included` / `missing_recording_files` 差异清单。
- **写入前校验（Verify-Before-Promote）**：
  - 先写入临时目录（`.verify-*`），执行 gzip/tar 完整性、版本兼容性、SHA-256 校验以及隔离临时目录内的 SQLite `PRAGMA integrity_check` 与 Ogg Opus 容器校验（帧、CRC、结束页；不执行音频解码），**全部通过后**才原子重命名为 `hub-*.tgz` 并更新 `lastBackup` 成功时间。
  - 空间不足、损坏或校验失败时清理临时文件，**保留上一份有效备份**，并持久化 `lastBackupError` / `lastBackupFailedAt`。
- **目录与权限**：沿用 `0700` 备份目录与 `0600` 归档文件权限；备份包含数据库中的认证材料及历史通信。部分独立 JSON 设置（如钉钉签名密钥）保存明文；归档属于敏感文件，应按权限隔离保管。新归档在快照中清除浏览器会话。旧归档没有摘要清单，可进行结构与数据库演练，但不能宣称摘要验证通过。

## 2. 录音索引与音频文件差异

备份与恢复校验界面明确区分：
- **数据库录音索引数**（`recording_index_count`）
- **归档实际包含的 `.ogg` 文件数**（`recording_files_included`）
- **缺失音频文件数与相对路径**（`missing_recording_files` / `missing_recordings`）

当未勾选“包含录音”或历史音频文件在磁盘上已缺失时，校验报告会显式发出告警，不会静默掩盖缺失文件。

## 3. 新 NAS 恢复后需重新授权的数据

| 项目 | 是否随通用通信备份恢复 | 新 NAS 恢复后所需动作 |
| :--- | :--- | :--- |
| 联系人、历史短信、通话记录 | 是 | 无需重新授权，校验后直接可查 |
| 录音文件 | 仅当备份包含 `.ogg` 且未缺失 | 核对 `missing_recording_files` 为 0 且 容器检查通过且实际播放通过 |
| 管理员登录会话 / Cookie | 否 | 所有浏览器重新登录 |
| iOS / 移动端配对凭据 | 仅随加密数据库迁移 | 若未同时迁移 `secretbox` 主密钥，需重新扫码配对 |
| RustSimHub 棒子蓝牙/LAN 配对凭据 | 仅在主密钥一致时可用 | 若更换新 NAS 主密钥，需在棒子侧重新授权配对 |
| Telegram Bot Token / 推送密钥 | 数据库内为密文 | 若未迁移 `secretbox` 主密钥，需在设置页重新填写 |
| NKN 钱包 / DHT 节点私钥 | 否（独立加密文件） | 需单独迁移原加密钱包/私钥或重新生成 |

## 4. 自动化恢复演练命令

```bash
CGO_ENABLED=0 go test -count=1 -v ./internal/hubbackup
```

覆盖场景：一致快照构建、隔离临时目录恢复、联系人/短信/通话可查、`.ogg` 容器完整性、录音索引缺失文件告警、损坏归档拒绝、SHA-256 篡改拒绝、不兼容版本拒绝、空间不足保留上一份有效备份。
