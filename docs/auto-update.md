# 在线更新

有新版本时，NasSimHub 会在后台下载并验证签名。顶栏出现一个会转的圆圈表示正在下载，验签通过后显示“立即升级”或“选择设备”。**安装始终要由管理员点击。**

适用范围：原生安装（`/opt/nassimhub` 或飞牛 `/vol2/nassimhub`）的 NasSimHub，以及已配对的 RustSimHub 棒子。Docker 安装的 NasSimHub 继续用原来的“软件更新”卡片拉取镜像，不走 BT，但仍会为棒子下载升级包。

## 固件版本

用户看到的版本为“大版本.迭代号”，例如 1.219。两端下一版从 1.219 开始。迭代号是整数，1.220 高于 1.219。测试通道另外标明 RC 或 Beta，不能将测试包误认作正式版。

原生打包脚本支持直接传入 `--version 1.219`。为兼容现有安装器、镜像发布和升级清单，VERSION 内部使用 1.219.0，原生发布标签为 v1.219.0。后续每次发版递增中间的迭代号，末段保留 0。历史非零补丁号不合并。签名校验及安装提交始终引用原始标签。设备端的数字迭代号继续用于验签和防降级。

## 下载来源

1. 内置 GitHub 地址：`Viper-Boss/NasSimHub` 和 `Viper-Boss/RustSimHub` 的 Releases。
2. BT 网络：GitHub 连不上、失败或 30 秒内平均低于 32 KB/s 时改用 BT。

启动 1 分钟后检查一次，之后每 6 小时检查一次，失败时 30 分钟后重试。

设置在“控制中心 › 升级 › 在线更新”：自动下载（默认开）、BT 网络互传（默认关）、接收测试版（默认关，保留已保存的通道偏好）。

**BT 互传会让其他节点看到你的公网 IP。** 上传限速 1 MB/s，只分享通过签名验证的升级包，关闭开关后立即停止。监听端口是 TCP 47577，没有端口映射也能下载，有映射时别人更容易从你这里下载。

## 怎样保证安全

- 每个包都用内置或已安装的 Ed25519 发布公钥验证。来源是 GitHub 还是 BT 都一样，验证不过就删除。
- NasSimHub 的包由 root 安装器复制后再验证一次，棒子也会自己再验证一次签名和型号。
- 不会降级，只接受更高的版本。
- 更新前仍会确认没有通话并备份，启动检查失败会自动切回原版本。

## 给局域网内的棒子升级

每种型号（UFI003 v02、UFI001C）只下载一个包。在“设备 › 节点配对”勾选本次要升级的棒子，点击“升级所选设备”并确认。旧版的自动安装试点已停用，重启也不会自动安装。

- 只更新在线、空闲、版本较旧的棒子。已授权的棒子无需再次输入密码。旧版未授权设备需输入各自的管理员凭据，账号不同请分批操作。
- 上一台装好并连续两次报告正常后才继续下一台，出现失败、回退或结果不明时停止。
- 需要通过 HTTPS 打开管理页，过程中不要关闭页面。
- 型号由棒子判断。NAS 不知道型号时会依次试两种包的预检，棒子会拒绝不符的包。
- UFI001C 上 epoch 208 及更早的固件会误拒自己型号的包，网页上传和 NAS 下发都会失败。要先用原有维护方式把它升到带自动更新的固件一次，之后就能从这里升级。

## 旧的 root 安装器

安装器本身不随应用更新。旧安装器可以照常升级，只是会从 GitHub 再下载一次；GitHub 连不上时需要新版安装器才能用 BT 下载的包。在新版源码目录执行一次即可替换：

```bash
sudo install -m 0755 deploy/native/nsh-native.py /usr/local/lib/nassimhub/nsh-native
```

## 发布者要做的事

`scripts/build-signed-release.sh` 会一并生成 `nassimhub-update.feed`。把它和升级包一起上传到同一个 Release。棒子的 `rustsimhub-update.feed` 由 RustSimHub 的发布工具生成。

Feed 是一份签过名的小清单，内容是版本号、文件哈希和 BT 标识。第一批能访问 GitHub 的安装会把它放到 BT 的 DHT 网络，此后完全连不上 GitHub 的安装也能找到新版本。没有 feed 的 Release 仍可从 GitHub 下载，但只能从 GitHub 得知。

给已有的 Release 补一份 feed（在保管签名密钥的机器上执行）：

```bash
python3 scripts/update-feed.py --product nassimhub --channel beta --tag v1.16.0-rc.1 --signing-key KEY.pem --out . nassimhub-linux-amd64.tgz nassimhub-linux-arm64.tgz
```

`.sig` 文件要放在对应的包旁边。测试版只写进 `beta` 通道，正式版只写进 `stable`；收测试版的安装两个通道都会看。

## 协议

BitTorrent v1 单文件种子，分块固定 256 KiB，`info` 只含 `length`、`name`、`piece length`、`pieces`，因此同一个文件在任何一端算出的 infohash 都相同。使用 BEP 3、5、9、10、43、44，只用 IPv4 和 TCP，不用 tracker。实现在 `internal/btlite` 和 `internal/autoupdate`，RustSimHub 有同协议的 Rust 实现。
