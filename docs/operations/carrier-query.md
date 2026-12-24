# 运营商定时查询 / Scheduled carrier SMS

管理员在 SIM 资产页展开一条已分配线路的历史记录，确认收件号码、指令和周期，再点击“确认并启用定时短信”。每条线路默认关闭。保存设置不会立刻发送短信。网关在所选时区的 09:00 至 20:00 之间按分钟检查，每台网关每分钟至多尝试一条，每条线路至少间隔 24 小时或 7 天。网关自动化关闭、全局或线路静默、换卡、漫游、没有可用运营商或发送权限时不执行。禁用再启用仍保留上次尝试时间。

固定指令按地区可能不同，启用前应核对当地运营商说明和资费。每个周期只发所选的一条查询。下表列出参考来源。

| 运营商 | 服务号 | 余额 | 套餐或流量 |
| --- | --- | --- | --- |
| [浙江移动](https://www.zj.10086.cn/aboutus/newsjc/advanced/diceng/index-wmfw-baozhi-sfmy-5.html) | 10086 | 查话费 | 查流量 |
| [中国联通](https://iservice.10010.com/elecService/message.html) | 10010 | CXYE | CXTCYL |
| [广东电信](https://m.gd.189.cn/gd/sms/) | 10001 | 102 | 108 |

提交状态与运营商回信分别显示。只提取可辨认的剩余量、余额和分钟等信息。不同地区回复格式可能无法识别，账单以运营商为准。提交结果不确定时，系统暂停后续查询，核对已发记录后再重新启用。记录存在私有数据目录的 carrier-queries.json 中，迁移新 NAS 时应重新授权。不要复制旧计划到新设备。

Administrators can opt in per line in SIM assets → history. Confirm the preset SMS, destination and interval with your local carrier. Regional availability and charges vary. The gateway checks schedules between 09:00 and 20:00 in its configured time zone, excluding quiet hours. One preset is sent per interval, at most one attempt per minute across the fleet. A card change, roaming, missing rights or unavailable service blocks dispatch. If submission is uncertain, automation for the line pauses until you check sent messages and explicitly re-enable it. A submitted request does not prove receipt or a balance. The SIM asset history only recognizes explicit fields returned by the carrier.
