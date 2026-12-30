# 双 NAS 离线增量同步

Linux 上的 `modemdeck standby` 只处理可信来源的[加密迁移包](nas-migration.md)。它不连接设备，不启动 API，不运行转发器，也不合并线上数据库。**采纳快照仅更新备机密文库的当前版本指针。** [设备接管和切回](standby-nas.md)仍需人工隔离旧端并由设备所有者撤销旧授权。

## 准备

在主机生成带清单的通信备份和已验证的 `.age` 迁移包。需要录音文件时在备份中勾选「包含录音」。用独立可信渠道把同一迁移密钥交给备机，权限为 0600 或 0400。两端均以专用账号创建私有工作目录与独立本地密文库。

```sh
umask 077
install -d -m 0700 /secure/standby-work /secure/standby-store /secure/portable
standby() {
  modemdeck standby "$@" -key-file /secure/keys/migration.key \
    -work /secure/standby-work -vault /secure/standby-store
}
```

两台机上的路径各自独立。工作目录、密文库与打包输出目录须由当前账号持有，不允许符号链接或其他账号访问。工作目录不得在密文库内。请预留足以同时放下压缩包、解包副本、重新打包结果及至少 512 MiB 余量的空间。密钥、工作目录和原始备份不得共享。目录所有者应受信任，本机文件系统需支持目录锁、同步及原子重命名。

## 主机导出

```sh
standby export -in /secure/export/first.age -parent none
```

记下 JSON 输出中的 `id`，通过可信渠道核对完整的 64 位小写十六进制编号。后续将上次编号赋给 `PREVIOUS` 再导出。每次都使用比上次更新的通信备份，重封同一备份不会产生更晚的备份时间。

```sh
standby export -in /secure/export/second.age -parent "$PREVIOUS"
```

导出会认证整个输入、验证备份清单与文件摘要、演练数据库迁移，随后按归档成员切为最多 4 MiB 的块。未变内容复用上版经校验的密文块。数据由项目的 secretbox 加密，块名取密文摘要，名称、明文摘要、分块密钥与父版本均存放于 age 加密的索引中。索引明文上限 32 MiB。文件长度、数量与版本间复用关系仍可能可见。保留所有版本和复用块，不要按文件时间删除旧块。

## 备机拉取与离线预览

仅把主机密文库通过已授权的只读挂载提供给备机，例如 `/mnt/standby-source`。给 `ID` 赋本次导出的完整编号。命令不创建共享、存储网络密码或启动监听服务。

```sh
standby pull -share /mnt/standby-source -id "$ID"
standby preview -id "$ID"
```

- `pull` 逐块重算密文摘要，仅拉取缺失或损坏的块，先写临时文件再原子发布。中断后重复同一命令。报告中的 `copied_blocks`、`copied_block_bytes`、`reused_blocks` 不含索引。此时 `verified` 为 false，表示尚未完整演练。
- `preview` 不需要网络或源机，仅读取备机密文库，在独立临时目录重建并验证归档，完成 SQLite、外键、录音结构和配置检查，再删除临时工作副本。查看 `verified`、`created`、`current`、`relation` 和 `counts`。对比录音索引、音频文件与缺失数量，结构校验不能证明人声可听。断电后应私下核查工作目录残留。
- 同步可以在两端通信服务运行时执行，但快照仅反映备份时点。两次导出之间的变化未包含在旧快照中。首次全量，后续增量传输，恢复采用整版选择，不做双向逐条合并。

## 处理分叉与采纳

核实来源及缺失录音后，将 `CURRENT` 设为刚刚预览的 `current`（首次为 `none`）。仅 `next` 可直接采纳，采纳会重新演练。

```sh
standby accept -id "$ID" -expect "$CURRENT"
```

| relation | 含义与处理 |
| --- | --- |
| next | 父版本为本机当前版本，或首次基线。 |
| current | 已采纳。上次响应未知时再次预览，不重复操作。 |
| stale | 时间早于或等于已采纳版本，拒绝回放。核对两端时钟并重新备份。 |
| branch | 缺少中间版本或来自其他分支。优先按顺序补齐。若确认以新分支为准，在上述命令末尾显式加 `-resolve-newer-branch`。不会覆盖旧快照或合并冲突记录。 |

版本检查以可信本地库的 `current` 和备份内时间为准。不要手工改指针或把旧库覆盖回当前库。命令使用独占锁，若预览后当前版本已变，必须重新核对。

## 生成离线迁移包

```sh
standby package -id "$ID" -out /secure/portable/selected.age
```

只允许刚刚采纳的版本。保留历史短信、联系人、通话、录音索引、已有音频与经迁移处理的数据库设置。独立设置文件只携带流量配额和暂停自动查询后的 SIM 资料。原始转发目的地、收件箱、接听自动化等只留在加密快照中。打包前清除登录会话、设备配对和待发送通知，暂停未完成待办的定时提醒，未决硬件请求保留原请求号并记为结果未知。不会重新发送历史短信或执行旧命令。

生成的标准迁移包拒绝覆盖同名文件。只有确认原控制端已停止或物理隔离之后，才可按[新主机迁入流程](nas-migration.md)恢复到全新目录。接管后先核实数据和设备唯一授权，再手动恢复确有需要的业务设置。

## English

Use the Linux commands above with a trusted migration key and separate private directories. Export the first verified age snapshot with `-parent none`, then pass the prior ID for incrementals. Mount only the source object store read-only. Retry the same pull to resume. Preview offline and compare counts before accepting with the exact previous ID. Older snapshots are rejected. Divergent newer branches need explicit selection. Packaging writes a new sealed migration archive without starting services. Physically isolate the previous controller and obtain a new single-device grant before switching. No automatic failover or bidirectional record merge is performed.
