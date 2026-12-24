# 新 NAS 加密迁移与定期恢复演练

适用 Linux 原生版，可在旧主机在线时导出和演练。正式迁入前先停旧主机的 API、硬件代理及其他控制器，核对所有线路空闲。**只有一个控制端能在线。** 命令仅生成新数据目录，绝不接入硬件、变更运行中的数据库或自动启动服务。

## 生成与核验

在旧主机控制中心创建一次[通信备份](nas-backup-restore.md)。如需音频，勾选「包含录音」。选择受信任的本地 Linux 文件系统，确保密钥目录和导出目录均为操作者私有。以下假定主程序在 PATH 中，`/data` 是源数据目录。请根据实际部署替换路径。

```sh
umask 077
mkdir -p /secure/keys /secure/export
modemdeck migration key -out /secure/keys/migration.key
modemdeck migration seal -key-file /secure/keys/migration.key \
  -in /data/backups/hub -out /secure/export/hub.tgz.age
modemdeck migration drill -key-file /secure/keys/migration.key \
  -in /secure/export/hub.tgz.age
```

- 密钥文件只需创建一次。由系统生成随机口令，权限须为 0600 或 0400。不要输出、截屏或把它写到命令行。另存离线副本。密钥丢失后无法解密。
- `seal` 接受单个 .tgz 文件，也可按备份目录中的标准 UTC 文件名选择最新一份。最新备份无效时直接失败，不静默降级到旧文件。使用 [age](https://github.com/FiloSottile/age) 流式加密，口令模式 scrypt 工作因子 18。**原始 .tgz 仍在原地，未加密**，由控制中心原有保留策略管理。不要把它与加密包一起发送。
- `seal` 完成前会重新解密并实际执行一次隔离恢复。独立的 `drill` 重复相同演练。先验证完整密文，再检查压缩包、格式版本、逐文件摘要、SQLite 完整性、所需数据表、Ogg Opus 结构、配置 JSON、迁移后数据库结构及外键。无清单的旧归档必须先重新备份。
- 查看返回的 `verified`、`counts` 和 `reauthorize`。若 `missing_recording_files` 大于 0，部分录音只有索引。验证成功也不保证音频齐全或可听。工具不打印号码、原始路径、密钥或消息正文。
- 密钥、加密包和迁入目录均拒绝覆盖，包括空目录及符号链接。文件系统须支持 Linux 原子无覆盖重命名。请给每次导出指定新文件名。演练临时明文只位于权限 0700 的私有目录，默认位于输入包旁，可用 `drill -work 私有目录` 另选位置。导出和恢复期间临时文件位于目标旁，需容纳压缩包、解压数据及至少 512 MiB 余量，建议预留 1 GiB 可用内存。断电后先确认没有任务运行，再检查遗留的 `.hub-migrate-*` 私有目录。

## 新主机一条命令恢复

将加密包与密钥通过不同的可信渠道交给新 NAS。先核验来源和备份日期。确认旧主机已离线且新主机的 API、代理和相关容器未启动。使用目标服务账号运行以下命令，指定尚不存在的全新目录，父目录必须可信且可写。

```sh
modemdeck migration restore -source-offline \
  -key-file /secure/keys/migration.key -in /secure/export/hub.tgz.age \
  -out /data-new
```

`-source-offline` 是运维人员确认，命令无法远程停用旧主机。只有所有检查通过后才整体提交新目录。恢复后按实际部署把数据库、配置和录音路径指向对应的 `/data-new/modemdeck.db`、`/data-new/homesim`、`/data-new/recordings`，检查属主和权限。核对重要联系人、短信、通话记录及录音，再启动一个控制端。切换失败时先停新端，再切回保留的旧端，已重新授权的设备需另行确认归属。

| 数据 | 迁移结果与后续操作 |
|---|---|
| 登录账号、联系人、历史短信、通话、线路配置 | 保留，清除浏览器会话和移动端配对凭据。重新登录并给手机重新扫码。 |
| RustSimHub 及其他节点 | 源端授权不复制，目标节点重置为未配对。原机离线后在设备侧核实并重新授权。请勿直接复制通信凭据文件。 |
| Telegram、代理、推送及自动任务 | Telegram 令牌和代理密码清空。转发通道、自动备份、修复、接听助理等暂停。环境变量凭据需另行配置，核对保留的转发 URL 和签名设置后手动启用。 |
| 加密收件箱 | 保留为 `homesim/hub-inbox.json.offline`。需原设置主密钥，目标不会尝试用新密钥读取。 |
| 独立文件、外部服务 | 迁移密钥与设置主密钥不同。设置主密钥、NKN 钱包、DHT 私钥、SIP 服务配置、TLS 私钥及固件签名材料均不随通用备份迁移，需另行配置。 |

## 每周演练

在隔离的 Linux 验证机使用 [service](../../deploy/restore-drill/nassimhub-drill.service) 和 [timer](../../deploy/restore-drill/nassimhub-drill.timer) 模板。要求 systemd 支持 LoadCredential，已建立无登录权限的专用账号 `nassimhub-drill`。默认程序路径为 `/opt/nassimhub/current/modemdeck`。提前将密钥单独置于 `/etc/nassimhub/migration.key`，限 root 读取。服务不联网、不修改输入包，只有临时演练目录可写。

```sh
install -d -m 0750 -o root -g nassimhub-drill /var/lib/nassimhub-drill
install -d -m 0700 -o nassimhub-drill /var/lib/nassimhub-drill/tmp
install -m 0440 -o root -g nassimhub-drill /secure/export/hub.tgz.age /var/lib/nassimhub-drill/hub.tgz.age
install -m 0644 deploy/restore-drill/nassimhub-drill.service deploy/restore-drill/nassimhub-drill.timer /etc/systemd/system/
systemctl daemon-reload
systemctl start nassimhub-drill.service
journalctl -u nassimhub-drill.service -n 10
systemctl enable --now nassimhub-drill.timer
```

每周日当地时间 04:00 至 04:30 运行，停机错过后补跑。它检验固定的加密包。每次产生新备份后需同步更新验证机的输入包，演练不会自行访问生产主机。保留上一份可用备份，先验证新输入再切换。停用定时任务可执行 `systemctl disable --now nassimhub-drill.timer`。

## English quick reference

The Linux `modemdeck migration` commands above create a separate recovery secret, seal a current manifest-bearing Hub snapshot into a standard age archive, and rehearse restoration offline. The original .tgz remains unencrypted. Keep the recovery secret separate from the archive. Import only trusted backups. Check missing audio counts even after a successful drill.

Stop the original controller before using `restore -source-offline`. This flag acknowledges isolation, it does not disconnect the old NAS. The command publishes a **new** data directory without starting any services. Review ownership and storage paths before activation. Reauthenticate browsers, mobile clients, nodes, Telegram and proxies. Review forwarding and other automation before re-enabling them. The encrypted inbox remains offline. Wallets and external keys need separate handling. The optional systemd timer tests the staged archive each Sunday. Refresh its input after each export.
