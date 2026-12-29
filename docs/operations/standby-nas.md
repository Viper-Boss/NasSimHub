# 多 NAS 接管演练 / Standby takeover

## 切换前核对

设备控制和[离线数据同步](standby-sync.md)相互独立。同步完成、PING 不通、NAS 掉线或证书核验成功均不会自动触发配对。无法确认旧端已停机或隔离时，保留现有授权，停止操作。按设备逐一切换，不能保证多台设备同时切换。

- **计划切换**时先导出清单，暂停业务，核对无通话或升级，关闭旧 NAS 的 API、代理、守护进程和容器自动重启。意外停机时需现场确认电源或物理隔离，不能仅依赖局域网断开。USB 和蓝牙也可能是控制通道。
- **在目标 NAS** 选「接管到备用机」或「切回原主机」。管理员通过 HTTPS 核验后会获得仅本次会话有效的 5 分钟凭证，绑定地址、证书、方向与权限。逐项确认原端隔离、设备空闲及所有者撤权。只有设备所有者签发的一次性配对码可建立新控制权。NAS 无法独立证明另一台机器已断电，仍需人工确认。
- **提交后**再核对设备上的唯一绑定。预检凭证只允许提交一次，配对后读取到通话或状态未知时不在本地保存新绑定。若设备已接受配对但本机尚未保存，先在设备端检查、撤销未完成的授权，确认双方状态后重新核验。切回同样需要逐项核对，不自动恢复旧密钥。

## 设备所有者

1. 先从正常工作的主 NAS 打开「设备 → SIM 节点配对 → 备用 NAS 接管」。导出清单并私下保存，核对条数。清单只覆盖配置了局域网地址的设备，仅含地址、TLS 证书指纹和通话、短信同步、短信发送开关。它包含内网信息，不能放入公开诊断报告。没有主机密码、配对密钥或旧授权。设备地址、证书或策略变化时重新导出。
2. 在备用 NAS 的相同入口导入自行保存的清单，逐台检查地址与权限，点击「只读核验设备身份」。导入仅在当前页面有效，预检不会产生绑定。**核验不表示主机已离线**。地址变化、证书不匹配、已有同证书绑定或设备不可用时先处理原问题，保留旧授权。没有可信清单时应由所有者现场核对设备后走常规配对。
3. 确认主 NAS 已关停或隔离、待接管设备没有通话或升级。使用棒子管理页的所有者账号打开「蓝牙 → NasSimHub 绑定 → 读取绑定 → 授权备用 NAS 接管」。不要求启用蓝牙。旧授权立即失效。核对成功后，棒子会给出一次性配对码。
4. 在备用机通过 HTTPS 输入对应设备的配对码，确认接管。只会在已核验的地址与证书上重新配对，不会把主机密钥复制过来。刷新两端确认仅一台 NAS 有效，检查线路、接打权限和短信同步。备用端短信转发和升级授权保持关闭，按需另行开启。更换绑定不自动迁移历史短信、录音、蓝牙或其他外设。
5. 若旧授权已撤销而未出现配对码，先刷新棒子绑定状态。未绑定时可用「显示一次性配对码」。接管结果未知时先查看两端，禁止盲目重试。主机恢复后不会自动抢回线路。要切回时，先隔离备用机、核对旧主机遗留的无效绑定并移除，重新核验、授权与配对。

本功能为按设备人工冷切换。不会因网络抖动自动切主，不会接续正在进行的通话。迁移业务资料时另按加密迁移程序操作。

## English

Export the LAN list from the primary under SIM node pairing. Keep it private. It contains addresses, certificate pins and call/SMS switches, never existing grants. Use your own copy only. Import it on the standby, select one stick and verify the TLS identity before changing anything. This check does not determine whether the primary is offline.

Isolate the primary and ensure no call or upgrade is active. In the stick owner's Bluetooth panel, read the current NAS binding and authorize standby takeover. Bluetooth can stay off. This revokes the old binding immediately. Submit the new one-time code on the HTTPS standby page. Confirm the active binding on both ends. Forwarding and update grants are off by default on the standby.

If uncertain, inspect both ends before retrying. Generate a fresh code only for an unbound device. Failback requires a new explicit grant in the reverse direction. Live calls, history and other transports are not moved automatically.
