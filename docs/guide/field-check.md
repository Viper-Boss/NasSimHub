# 四线路升级核验 · Four-line upgrade check

2026-12-19　·　[English](#english)　·　[NasSimHub](https://github.com/Viper-Boss/NasSimHub/commit/3e338be0ca5852db2f4e83a1c1522e7a48924fe0)　·　[RustSimHub](https://github.com/Viper-Boss/RustSimHub/commit/c641b49cca51b7c1ada2d2f1b2fad91afc7470cf)

**环境**　飞牛 ARM64，NasSimHub `v1.15.0-hub.20261219.8`，两根 UFI001C 与两根 UFI003_MB_V02。四根设备原先均已配对。本次仅更新应用，未刷写基带、引导程序或校准分区。

| 核验项 | 结果 |
| --- | --- |
| 构建 | WSL 交叉编译。NAS 前端 784 项契约测试、60 项运行测试及 5 个后端包的测试通过。 |
| NAS | 前端和 API 版本一致。应用、数据库、硬件代理、ModemManager 就绪。SQLite 备份和升级后完整性检查通过。 |
| 设备升级 | 两种板型先离线验证签名、确认和回退。四台逐台从 197 更新至 198，核对运行版本及每台 43 份控制台资源。每台保留 197、196。 |
| 配对与线路 | NAS 配对文件未改变。四台均在线、已驻网，四条线路均有号码和有效信号读数。设备端短信转发服务运行，NAS 额外转发关闭。 |

**本次没有验证**　首次发现和配对、NAS 网页批量升级、真实短信投递、通话与双向音频、并发接听、连接切换。能力字段反映设备上报状态，实际通信需要独立测试。

## English

**Setup**　ARM64 fnOS running NasSimHub `v1.15.0-hub.20261219.8`, with two UFI001C and two UFI003_MB_V02 sticks already paired. This application update left the baseband, bootloader and calibration partitions untouched.

| Check | Result |
| --- | --- |
| Build | Cross-compiled in WSL. All 784 NAS web contract tests, 60 runtime tests and tests in five Go packages passed. |
| NAS | Web and API versions matched. The application, database, hardware agent and ModemManager reported ready. SQLite backup and post-upgrade integrity checks passed. |
| Sticks | Both boards passed offline signature, confirmation and recovery tests. All four upgraded individually from application 197 to 198. We verified the running version and 43 console assets per stick. Versions 197 and 196 were retained. |
| Lines | The NAS pairing file was unchanged. All four sticks were online and registered. All four lines returned numbers and valid signal readings. Stick forwarding services were running and extra NAS forwarding stayed off. |

**Outside this check**　First-time discovery and pairing, bulk upgrades through the NAS UI, live SMS delivery, calls and two-way audio, simultaneous calls and transport failover. Capability flags alone cannot verify end-to-end communication.
