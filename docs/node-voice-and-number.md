# 配对棒子的号码和 IMS 检测

## 本机号码

在「设备 → 选中棒子 → SIM → 本机号码」补填带国家或地区码的号码，例如以 `+` 开头的国际格式。保存后，拨号器从 NAS 当前线路读取号码。保存时会核对所选线路和当前 SIM，号码不会写入 SIM。旧版棒子的管理员界面可以显示本机号码，但 NAS 配对协议不一定上报该字段。请勿根据设备 ID、IMSI 或 ICCID 推算号码。换卡后要重新核对。

## 检测远程节点

在有 SSH 管理权限的电脑上运行下列命令。使用已核对主机密钥的 SSH 公钥登录账号，且该账号须能在棒子上执行只读 QMI 查询。NAS 和棒子地址均填局域网 IPv4。默认 NAS HTTPS 端口为 7577，可用 `--port` 修改。

```sh
python3 scripts/node-ims-sync.py "$NAS_IP" "$NODE_IP" --ca "$NAS_CA_PEM" --ssh-user "$NODE_USER"
```

按提示输入 NAS 网页管理员账号和密码。程序验证 HTTPS、已配对设备证书和 SIM 线路代次。它只向 NAS 保存本次检测时间、代次和结论，退出时注销会话。每次只查一台，完成后刷新设备通话页。不会在 NAS 或节点安装定时任务。

只想在设备上查看结果时，可通过已验证的 SSH 会话执行 `sh scripts/node-ims-check.sh` 的内容。探针依赖 qmicli、mmcli 和 timeout。离线测试使用 `sh scripts/tests/node-ims-check.sh`。

| 结果 | 条件 |
| --- | --- |
| volte | IMS 已注册，语音服务可用且承载为 WWAN，同时驻网 LTE |
| vowifi | IMS 已注册，语音服务可用且承载为 WLAN 或 IWLAN |
| unregistered | 调制解调器明确报告 IMS 未注册 |
| unknown | IMSA 查询不可用、语音未就绪，或制式不明确 |

检测记录只作参考。NAS 只接收两分钟内的采样，换卡、离线或超过 24 小时后不再作为当前线路的有效检测数据。页面打开时重新加载可查看最新结果。实际通话中优先使用该通话上报的承载。缺少承载时显示未上报。软件不会据此自动写入 MBN、NV、APN 或强制更改网络制式。

## VoWiFi 适配边界

棒子与 NAS 通过 Wi-Fi 传输控制和音频，无法据此判断运营商 Wi-Fi Calling 是否激活。上面的探针只识别设备已注册的服务。要新增原生 VoWiFi，仍需运营商开通、兼容的 SIM 鉴权接口、ePDG 连接、IMS 注册，以及呼叫和媒体验证。可供独立试验的参考有 [pagecat/vowifi_gateway](https://github.com/pagecat/vowifi_gateway) 和 [shannon-ims](https://github.com/deeeeeeeeap/shannon-ims)。前者以 PC/SC 读卡器为接入方式，后者提供蜂窝模组接入和 IMS 注册参考。本项目未打包这些服务。
