# 多线路 IMS 检查 · IMS checks for paired nodes

在管理电脑运行。只填已配对棒子的局域网地址，按命令参数顺序逐台检测。一个 NAS 会话支持 1 至 16 台设备。无需在棒子上安装额外服务。

## 准备

- 使用 Python 3.11 或更新版本。校准管理电脑和 NAS 时钟。NAS 管理证书需覆盖所填 IP，用 `--ca` 指定受信任的 CA 文件。
- 各棒子使用同名 SSH 公钥账号。先独立核对并记录每台 SSH 主机密钥。账号需能只读查询 QMI 和 ModemManager。
- 棒子需要 `qmicli`、`mmcli`、`timeout`、`ip`、`openssl`、`sha256sum` 和常见 POSIX 命令。NAS 端需有对应的 Wi-Fi 配对路径与证书指纹。

```sh
python3 scripts/node-ims-sync.py "$NAS_IP" "$NODE_A" "$NODE_B" "$NODE_C" "$NODE_D" \
  --ca "$NAS_CA_PEM" --ssh-user "$NODE_USER"
```

按提示输入 NAS 网页管理员账号及密码。带一个棒子地址即可单独复查。默认 HTTPS 端口为 7577，可用 `--port` 指定。程序只输出设备序号和结论。若有设备未确认，其他设备继续执行，整批返回非零退出码。连接超时时可能无法判断 NAS 是否已收到记录，请先刷新网页。

设备需在线、已驻网且当前无上报通话。超过 30 秒未更新的状态不作为检测依据。读取前验证 SSH 主机和配对证书，读取后等待 NAS 新一轮采样，再次匹配设备、证书和 SIM 代次。换卡、断线、超时或状态不一致均不提交本次结果。既有检查结果按 NAS 有效期规则处理。程序不写设备配置，不发送短信或拨号。

| 结果 / Result | 判断依据 / Evidence |
| --- | --- |
| `volte` | IMS 已注册，语音服务可用，承载为 WWAN，同时只有 LTE 驻网证据。Registered IMS voice over WWAN with LTE confirmed. |
| `vowifi` | IMS 已注册，语音服务可用且报告 WLAN 或 IWLAN。Registered IMS voice over WLAN or IWLAN. |
| `unregistered` | 调制解调器明确报告未注册。The modem explicitly reports no IMS registration. |
| `unknown` | 证据缺失、冲突、通道不支持或语音服务尚不可用。Insufficient or conflicting evidence. |

这些是带时间的诊断结果。NAS 只接受两分钟内的样本，超过 24 小时或更换 SIM 代次后失效。正在通话的实际承载需单独核实。连接 NAS 的 Wi-Fi 不能证明已开通运营商 Wi-Fi Calling。[号码和承载说明](../node-voice-and-number.md)

## English

Run the command above from a trusted management computer using Python 3.11+, synchronized clocks, the NAS CA file and preverified SSH host keys. List one to sixteen distinct private IPv4 addresses in the desired order. Use a common key-based SSH account with read access to QMI. Enter NAS credentials interactively. Each node must be paired over LAN, online, registered and idle. After the probe, the tool waits for a newer NAS poll and compares identity, certificate and SIM generation before submitting a dated observation. A failed node does not stop the batch. Output uses ordinal numbers. Any unconfirmed node produces a nonzero exit code. A saved observation does not enable a carrier feature or establish the bearer of a live call.

## 离线测试 · Offline tests

```sh
python3 -B scripts/test_node_ims.py
sh scripts/tests/node-ims-check.sh
```
