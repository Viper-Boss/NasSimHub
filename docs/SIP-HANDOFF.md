# 将座机通话转到手机 / Moving a desk phone call to a mobile

## 当前可以怎么用

需要把一通正在进行的 SIM 电话交给手机时，请用手机上的 **SIP 软电话**，为它配置独立分机。示例中，座机是 201，手机是 203。

1. 在 [SIP 家庭电话](SIP-HOME-PHONE.md) 的对应 SIM 路由中，将 203 加入首轮或后备振铃组，并开启该线路的通话中转接。加入振铃组会让手机在对应轮次也收到普通来电。
2. 在手机上用分机 203 的凭据注册，确认可用内线拨通。建议先在可信局域网或已配置的 VPN 内验证。按键模式选择 RFC 4733。
3. 接通 SIM 电话后，在 201 上按 `**203#`，等手机响铃并接听。接听后原座机退出，蜂窝通话和已开启的录音继续。手机无人接听时，约 20 秒后停止尝试，保留原通话。**接听前不要挂断原座机。**

| 目标 | 支持情况 |
| --- | --- |
| 本线路已授权的 SIP 座机或手机软电话分机 | 可转接，需目标端接听 |
| NasSimHub 网页、原生 iOS 客户端、AirSIM 配对端 | 可以按各自权限处理可接来电，不能接管已由 SIP 接通的电话 |
| 外部手机号码、其他 SIM 的专属分机 | 不允许通过此功能转接 |

## 为什么网页登录后仍无法接管

每次 SIP 通话有独立的控制权限和音频连接。SIP 转接仅替换交换机桥中的话机，SIM 的通话租约和 PCM 音频流继续由原 SIP 网关持有。同一管理员的网页会话和手机客户端各有独立身份，不能凭通话编号、媒体标记或同一账号强制抢占、续租或释放正在使用的连接。

跨协议转接尚未实现。要支持它，原话机必须明确选择当前获准使用该 SIM 的目标会话，目标端须在限时邀请内接受。服务器还需在不传递通话音频的前提下准备目标 WebRTC 连接，核对通话、SIM 代次和双方授权后统一切换控制权与音频。取消、超时或新连接失败时应保留原通话，切换成功后原 SIP 清理流程不得再挂断该通话。

## English

Use a dedicated SIP softphone extension on the mobile device. Enable transfers for the SIM route, add the extension to its first or fallback ring group, and confirm internal calls work. This also enrolls the softphone in that ring stage for regular incoming calls. During a cellular call, dial `**203#` from the desk phone to reach extension 203 using RFC 4733 DTMF. Stay on the line until the other phone answers. An unanswered transfer expires after about 20 seconds and leaves the original call connected.

The SIP bridge replaces the phone leg and retains the cellular lease, media stream and any ongoing recording. Transfers to external numbers, unlisted extensions, NasSimHub web sessions, native iOS sessions and AirSIM pairings are unsupported. A shared account does not confer ownership of an active call. Future cross-protocol handoff requires explicit source and recipient consent, recipient readiness, atomic lease and media migration, and preservation of the original session on failure.
