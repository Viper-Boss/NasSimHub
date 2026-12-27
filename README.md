<div align="center">

# NAS 猫窝 · NasSimHub

**一台 NAS 管理多张 SIM 卡，在浏览器里收短信、接电话、看线路状态。**

[English](README.en.md) · [试用](#本地试用) · [部署](#部署到-nas) · [配对](#接入-rustsimhub) · [常见问题](#常见问题)

[![CI](https://github.com/Viper-Boss/NasSimHub/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/Viper-Boss/NasSimHub/actions/workflows/ci.yml)
[![Linux](https://img.shields.io/badge/Linux-x86__64%20%2F%20ARM64-146782)](deploy/README.md)
[![License](https://img.shields.io/badge/License-PolyForm%20NC%20%2B%20AGPLv3-6355b5)](NOTICE.md)

<a href="docs/images/guide/zh-home.png"><img src="docs/images/guide/zh-home.png" alt="通信概览。四条线路的号码、信号和状态与最近短信、NAS 资源并排显示" width="100%"></a>

<sub>四线路演示 · <a href="docs/images/guide/zh-mobile.png">手机布局</a> · <a href="docs/images/guide/zh-home.png">查看原图</a> · <a href="https://github.com/Viper-Boss/RustSimHub">棒子端 RustSimHub</a></sub>

</div>

NasSimHub 是一套自托管的通信控制台。每根棒子负责自己的蜂窝连接，NAS 把不同线路的消息、通话和设备状态放在一起。你可以让一张卡只接收短信，另一张卡负责通话，再给家人分配他们能使用的线路。

**已经在棒子上配置了短信转发？** 保持「汇总短信」开启、「NAS 额外转发」关闭。你可以在 NAS 上读到短信，原来的通知仍由棒子发送。

[家庭通信指南](docs/guide/communications-32.md) · 在本开发分支查看多卡诊断、主备线路、座机响铃、录音和短信归档的用法与离线演练。

## 从一条短信开始

| 查收消息 | 回拨电话 |
| --- | --- |
| [![短信会话、线路标签和顶部验证码列表](docs/images/guide/zh-messages.png)](docs/images/guide/zh-messages.png) | [![通话详情、来源线路和录音播放器](docs/images/guide/zh-calls.png)](docs/images/guide/zh-calls.png) |
| 顶部查看最近验证码，按未读或线路筛选。回复前核对会话里的 SIM 标签。 | 从记录里确认来电线路与时间。启用录音后，在详情里回放对应片段。 |

截图取自 [3e338be](https://github.com/Viper-Boss/NasSimHub/commit/3e338be0ca5852db2f4e83a1c1522e7a48924fe0) 的网页，使用合成数据和遮罩号码。图中的短信、验证码、占用率和设备地址均为示例。

## 本地试用

只想先看看界面，可以用 Node.js 24 在电脑上启动演示。无需插卡，也不会向运营商发起呼叫或发送短信。

```sh
git clone https://github.com/Viper-Boss/NasSimHub.git
cd NasSimHub/web
npm ci
VITE_MODEMDECK_FIXTURE=1 npm run dev -- --host 127.0.0.1 --port 5174 --strictPort
```

在 Windows 的 PowerShell 中，完成 `npm ci` 后可直接运行 `.\preview.cmd` 代替最后一行。打开 [本地演示](http://127.0.0.1:5174/)，按 `Ctrl+C` 停止。

## 部署到 NAS

准备 Linux x86_64 或 ARM64、Docker Engine 和 Compose 插件。升级已有实例前，先备份数据库、配对配置、证书和密钥，确认有可用的旧版本。

> [!IMPORTANT]
> 默认的 `simple` 模式会停用宿主机的 ModemManager 等服务，接管本机蜂窝模组。共享主机请先阅读 [advanced 模式](deploy/README.md#advanced-mode)。飞牛用户先看 [fnOS 部署与预检](deploy/fnos/README.md)，尤其要核对数据和录音挂载目录。

在仓库根目录先运行 `./install.sh --help`。确认是可独占模组的专用主机后，用 `sudo ./install.sh --git` 从当前源码构建安装。默认仅监听本机，首次在主机上打开 [HTTPS 控制台](https://localhost:7577) 创建管理员。局域网访问需要配置 `--bind-address` 和 `--tls-hosts`，并信任相应证书。

## 接入 RustSimHub

1. 在可信局域网内，先确认棒子控制台可以登录、SIM 已驻网，且设备支持 NAS TLS 服务。进入 **设备 → SIM 节点配对**。
2. 选择自动发现的设备，或填写棒子的局域网 IPv4。核对地址后，输入**棒子管理员**的用户名和密码。新版未绑定设备支持一次验证完成配对。需要手动校验证书时，展开高级配对。
3. 为这根棒子选择权限，点击 **验证并配对**。回到首页核对线路和号码，再继续添加下一根。

[![SIM 节点配对页，展示地址、管理员凭据和每台设备的四项权限](docs/images/guide/zh-sim-nodes.png)](docs/images/guide/zh-sim-nodes.png)

| 每台设备独立设置 | 默认 | 作用 |
| --- | --- | --- |
| 汇总短信 | 开 | 新收到的短信同步到 NAS。关闭后保留历史，同时停止 NAS 额外转发。 |
| 允许发短信 | 开 | 从 NAS 选择这张卡发短信。只收不发时可关闭。 |
| 接管电话 | 开 | 允许 NAS 拨号、接听和挂断。变更前先结束通话。 |
| NAS 额外转发 | 关 | 开启后，NAS 也会执行匹配的转发规则。若收件人相同，可能重复通知。 |

一根棒子一次只授权一台 NAS。更换 NAS 时先核对原授权，从旧 NAS 列表移除记录不会自动撤销棒子端授权。不要把设备管理端口或 TLS 7602 映射到公网。

## 设备与能力

使用标准 SIP IP 电话时，可在 [SIP 家庭电话交换机](docs/SIP-HOME-PHONE.md) 配置独立分机、SIM 外呼选择和来电振铃组。

| 接入方式 | 适用场景 | 说明 |
| --- | --- | --- |
| [RustSimHub](docs/RUSTSIMHUB-MANAGED.md) | 多根 UFI001C、UFI003_MB_V02 集中管理 | 可按设备设置权限，查看信号和运行状态。已配置的连接按 USB 网卡、Wi-Fi、蓝牙顺序选择。[多连接说明](docs/rustsimhub-multitransport.md) |
| USB 蜂窝模组 | QDC507、EG25-G 等直连设备 | 语音取决于固件、音频接口和运营商。先验证呼叫控制，再验证双向声音。 |
| 中兴 F50 | 查看状态、短信和流量 | 通过设备 HTTP 接口接入。可用功能随固件而异，不作为语音线路推荐。 |
| [AirSIM iPhone](docs/AIRSIM-COMPAT.md) | 从手机使用已授权线路 | 每次配对最多选择 32 条线路。这个数字表示授权范围，不代表同时通话数。 |

**实机记录 · 2026-12-19**　ARM64 飞牛 NAS 更新后，原有的四根棒子均重新上线并注册。四条线路都返回了号码、信号和通话、短信能力，原有权限保持不变。此次没有实拨、发送短信或测试并发通话。[核验范围](docs/guide/field-check.md)

## 常见问题

<details>
<summary><strong>为什么能看到号码，却没有信号格？</strong></summary>

号码可以来自 NAS 保存的线路设置。信号格需要棒子上报当前 SIM 的有效采样。先检查设备在线和蜂窝注册状态，再确认两端支持信号上报。缺少读数时不能据此判断信号为零。

</details>

<details>
<summary><strong>两根棒子的型号一样，怎样避免拨错卡？</strong></summary>

在设备页给线路设置不同的名称和颜色。号码缺失时，在 **设备 → 选中棒子 → SIM → 本机号码** 填写带国家或地区码的号码。它只保存在 NAS，换卡后需重新核对。[号码与 IMS 检查](docs/node-voice-and-number.md)

</details>

<details>
<summary><strong>关掉网页后还能收到短信通知吗？</strong></summary>

可以。在 **控制中心 → 手机与成员 → 后台通知** 开启，新短信和未接来电会以系统通知显示。需要证书受信任的 HTTPS 地址，并且浏览器和 NAS 都能连上浏览器厂商的推送服务；国内网络通常连不上 Chrome 使用的谷歌服务。[后台通知说明](docs/web-push.md)

</details>

<details>
<summary><strong>两台 NAS 能互相转发短信吗？</strong></summary>

可以。在 **网络 → NAS 直连** 用配对码配对一次，两台 NAS 会通过公共 BT 网络找到对方，加密后直接互传新短信和未接来电，不需要公网 IP 或中间服务器。能否直连取决于两边的路由器和运营商；已在模拟网络中验证，尚未在真实运营商网络中验证。[NAS 直连说明](docs/nas-direct.md)

</details>

<details>
<summary><strong>电话接通但没有声音，先查什么？</strong></summary>

先确认浏览器已信任 HTTPS 证书，允许麦克风，输出设备选择正确。再检查模组音频通道、该线路的通话权限与媒体连接。4G 注册或信号格不能证明 VoLTE、VoWiFi 或双向音频已经可用。[通话控制说明](docs/call-ownership-and-convergence.md)

</details>

## 开发与许可

在 `web/` 运行 `npm test`、`npm run lint` 和 `npm run build`。后端在仓库根目录和 `agent/` 分别运行 `go test ./...`。完整环境见 [CI 工作流](.github/workflows/ci.yml)。

本项目基于 [ModemDeck](https://github.com/human-agent65535/ModemDeck)。衍生部分沿用 [PolyForm Noncommercial 1.0.0](LICENSE)，仅限非商业用途。NasSimHub 原创新增部分按 [GNU AGPL v3](LICENSE-AGPL.txt) 授权。请按 [许可范围](NOTICE.md) 核对具体文件，分发时保留 [第三方声明](THIRD_PARTY_NOTICES.md) 与 [上游署名](UPSTREAM.md)。

[上游硬件与构建参考（历史版本）](https://github.com/Viper-Boss/NasSimHub/blob/3e338be0ca5852db2f4e83a1c1522e7a48924fe0/README.md) · [部署说明](deploy/README.md) · [问题反馈](https://github.com/Viper-Boss/NasSimHub/issues)
