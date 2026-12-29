# SIP 家庭电话交换机 / SIP home phone system

NasSimHub 使用独立的 Asterisk PJSIP 交换机接入标准 SIP 电话。家庭分机之间的通话由 Asterisk 完成，SIM 外呼和来电通过 NasSimHub 的现有线路权限、通话租约和双向 PCM 媒体服务进行。

- [总机、振铃时段与路由预览 / Switchboard and schedules](SIP-RING-SCHEDULE.md)
- [跨端接力、保持与等待 / Transfers and local hold](SIP-HANDOFF.md)
- [家庭语音信箱 / Family voicemail](operations/family-voicemail.md)
- [本机交换机验收与实机检查表 / PBX acceptance](acceptance/home-pbx.md)

## 家庭组网

| 分机示例 | 房间 | 外呼配置示例 |
| --- | --- | --- |
| 201 | 客厅 | 默认 SIM 1，允许 SIM 1、2 |
| 202 | 书房 | 默认 SIM 2，允许 SIM 2 |
| 203 | 卧室 | 仅家庭内线 |

- 201 拨 202 即可呼叫书房电话。
- 201 拨 `9` 加外部号码，使用该分机的默认 SIM。
- 201 拨 `*2*` 加外部号码，选择编号 2 的 SIM。线路编号与真实 SIM 由管理员映射。
- 为 SIM 1 设置 201、203 同时振铃时，任何一部分机接听后，另一部分机停止振铃。蜂窝通话需要成功获取 NasSimHub 的控制租约。
- 网页、手机和 SIP 电话之间仍遵循同一个蜂窝通话所有权规则。不可用或无权访问的线路不会自动改用其他 SIM。

可选外呼号码格式为 3–20 位数字，或前置国际区号加号。IP 电话若启用自定义拨号规则，应保留 `9` 和 `*编号*` 前缀并交给 NAS。

## 分组振铃与通话中转接 / Ring groups and transfers

在 SIM 路由中选择首轮分机。默认同时响铃，顺序模式按列表依次呼叫，可用上移按钮调整顺序。可以另选一组无人接听时同时响铃的分机。每轮可设 4–30 秒，留空按轮数平分 30 秒，每轮至少 4 秒。运营商提前结束来电时，后续分机不会响铃。

每条 SIM 单独授权通话中转接，默认关闭。启用后，已接通的座机按 `**203#` 呼叫分机 203，等对方接听后原分机自动退出。无人接听约 20 秒后取消转接，原通话继续。提前挂机会结束通话。目标 SIP 分机必须在该线路首轮或后备组内，不能转给自己或外线。使用 RFC 4733 按键，启用后双星号为保留前缀。也可从本线路获授权的新版网页或 iOS 客户端申请六位码，座机按 `**六位码#` 后在目标设备确认接听。

Choose simultaneous or ordered ringing per SIM. An optional separate fallback group rings together on no answer. Each stage lasts 4–30 seconds, or 30 seconds divided across stages with a minimum of four seconds. The cellular caller must still be ringing. Transfers are opt-in per SIM. During a connected SIM call, enter `**203#` via RFC 4733 and stay on the line until the new extension answers. The original handset stays connected if the target fails to answer within 20 seconds. A SIP destination must be a different extension in either group. For an authorized web or iOS session, request a six-digit code on that device, dial `**code#` on the desk phone and accept on the receiving device.

## 安装与使用

本部署方式用于 NasSimHub 后端直接运行在 Linux 宿主机上的情况。Asterisk 使用独立容器和宿主网络，使 ARI 及内部音频连接使用回环地址。现有 Docker Compose 网桥部署需先配置相同的运行网络及 SIP、RTP 端口，不能直接照搬宿主机的绑定地址。

1. 建立仅 NasSimHub 服务用户可读写的 SIP 状态目录（权限 0700），保存一份随机生成的 ARI 密码（权限 0600）。不要把它加入 Git 仓库。
2. 为 NasSimHub API 服务配置以下环境变量。把路径替换为实际宿主路径，并让 Asterisk 容器以可读取上述文件的同一 UID/GID 运行。

   ```ini
   MODEMDECK_SIP_STATE_DIR=/path/to/private/sip-state
   MODEMDECK_SIP_ARI_URL=http://127.0.0.1:18088/ari
   MODEMDECK_SIP_ARI_USER=nassimhub
   MODEMDECK_SIP_ARI_PASSWORD_FILE=/path/to/private/sip-ari-password
   MODEMDECK_SIP_LISTEN_IP=192.168.1.100
   MODEMDECK_SIP_PHONE_NETWORK=192.168.1.0/24
   MODEMDECK_SIP_PORT=5060
   ```

3. 重启更新后的 NasSimHub 后端，确认状态目录中生成 `current` 与私有配置。进入 `deploy/sip/`，设置同一 `MODEMDECK_SIP_STATE_DIR`、`MODEMDECK_SIP_ARI_PASSWORD_FILE`、`MODEMDECK_SIP_ARI_USER`，如非 root 服务同步设置 `MODEMDECK_SIP_UID` 和 `MODEMDECK_SIP_GID`，运行 `docker compose up -d --build`。
4. 打开 NasSimHub **设备 → SIP 家庭电话**。填写 NAS 的局域网 IPv4、允许电话所在网段，启用 SIP，添加分机与 SIM 路由。
5. 保存后复制新分机注册密码。IP 电话中填写 NAS IP、SIP 端口（默认 5060）、分机号作为账号和认证用户名、分机密码，选择 UDP 或 TCP，音频优先选择 G.711 A-law/μ-law。

仅允许明确的私网网段。Asterisk 22 优先使用 SHA-256 SIP Digest 认证，同时保留旧款电话所需的 MD5 Digest 兼容。ARI 仅在 NAS 回环地址监听，不应对外发布。路由器不应将 SIP 5060 或 RTP 19000–19255 转发到互联网。公网远程电话应通过受控的 VPN 到达局域网。局域网 IP 电话的普通 SIP 和 RTP 默认不加密，选择可信电话网段。

新分机密码仅在保存成功时显示，可以通过设置重新生成。配置更新要求交换机空闲，先写入一个一致的配置目录，再切换、重载 Asterisk。失败时尝试恢复上一代，保留当前和前一代的私有配置。不要直接编辑正在使用的配置目录。

## 测试

`go test -race ./internal/siphub ./internal/httpapi` 检查线路路由、Asterisk 配置、PCM/RTP 和 HTTP API。

在安装 Asterisk 22 与 Python 3 的 Linux/WSL 环境，运行 `bash scripts/test-sip-asterisk.sh`。该测试使用仅在回环地址监听的独立 Asterisk 实例，以及模拟的蜂窝后端。覆盖注册、错误密码、内线双向 RTP、并发外呼、SIM 选择、独立来电和配置重载。真实 SIM、IP 电话型号以及运营商通话另行验收。

## English quick start

NasSimHub integrates standard SIP desk phones using a separate Asterisk PJSIP server. Internal extensions call one another directly. Prefix cellular calls with `9` for the extension's default SIM, or `*selector*` to choose a permitted SIM. Incoming SIM routes can ring one or multiple extensions.

For a native Linux NasSimHub API deployment, configure the private state directory, loopback ARI URL, ARI username, and owner-only password file above. Use the supplied compose file in `deploy/sip/` to run Asterisk on the same host network. Enable the service in **Devices → SIP phones**, choose the private LAN address and phone subnet, and configure extensions and SIM routes. Enter each extension's SIP credentials into your phone. G.711 A-law and μ-law are supported.

The SIP endpoint has a private-network ACL, independent authentication per extension, and explicit SIM route permissions. ARI is local-only. Avoid exposing SIP or RTP directly to the Internet.

References: [Asterisk PJSIP endpoint configuration](https://docs.asterisk.org/Configuration/Channel-Drivers/SIP/Configuring-res_pjsip/PJSIP-Configuration-Sections-and-Relationships/) and [ARI external media](https://docs.asterisk.org/Development/Reference-Information/Asterisk-Framework-and-API-Examples/External-Media-and-ARI/).
