# 局域网安装与升级验收

安装及原生更新会在日志中输出只读检查结果。飞牛更新器需将同一版本的 `lan_check.py` 与 `nsh-native`、`fnos_layout.py` 一起安装在受信任的目录，文件归 root 所有，组与其他用户均不可写。旧版缺少脚本只会记录未检查。工具不会写入防火墙，不自动放行端口。

1. 在 NAS 上执行 `python3 -I deploy/native/lan_check.py --port 7577 --media 7881 --client "$CLIENT_IPV4"`。使用实际监听端口，媒体端口以 MODEMDECK_CALL_MEDIA_UDP_PORT 或 Docker 映射为准。未固定媒体端口时省略 --media。
2. `web_listener` 为 loopback 时先核对绑定地址。not_seen 时核对服务状态、Docker 发布端口和转发方式。Docker 使用 DNAT 时可能没有本机监听套接字。ipv6 不代表 IPv4 可用。`return_route` 为 unconfirmed 时核对回程路由、VLAN 和客户端隔离。
3. 在同一局域网另一台电脑运行 `python3 -I lan_check.py --peer "$NAS_IPV4" --port 7577 --ca "$TRUSTED_CA"`，用独立核对过的公开 CA。ready 仅证明该客户端通过 HTTPS 读到了就绪状态。certificate_untrusted 需检查证书信任与 IP 匹配。timeout 同时可能来自路由和防火墙。refused 时检查拒绝规则、服务状态及实际映射端口。
4. 主机防火墙结果只是 IPv4 iptables 线索，不推断规则优先级、nftables 或 1Panel 最终决策。即使看到 explicit_rule_seen，仍要做客户端验证。确需变更时先让管理员确认来源网段、端口及协议，在 1Panel 搜索现有等效规则，已存在就不重复创建。无等效规则时仅对确认过的家庭局域网新增一条带备注的管理端口 TCP 规则，记录编号。不要把管理页开放到公网。
5. 记录变更前后、重载规则后及重启后的相同两组测试结果。撤销时只删除本次新增的规则并复测，保留既有规则和 SSH 管理通道。脚本可反复运行，不会添加或移除规则。
6. WebRTC 另行检查实际媒体监听与 NAT 映射，在授权通话中核验两端的接收统计和听感。UDP 端口存在也不足以证明双向音频，脚本始终将其列为 not_tested。
