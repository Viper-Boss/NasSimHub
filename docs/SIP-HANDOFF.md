# 将座机通话转到网页、iPhone 或另一部分机

## 座机转网页或原生 iOS

1. 在设备 → SIP 家庭电话中，为对应 SIM 线路开启通话中转接并保存。默认关闭。座机使用 RFC 4733 按键。
2. 用有权使用该线路的账号，在新版网页或新版 iOS 客户端打开这通正在进行的电话，选择接收座机转接。保持页面在前台。网页需要 HTTPS 和麦克风权限。远程连接还需要可用的 TURN 配置。
3. 在 60 秒内，在原座机连按两次星号，输入目标端显示的六位码，再按井号。请核对线路和目标设备，不要使用陌生人提供的码。
4. 邀请发出后，在目标设备上点接听，允许麦克风和音频播放，保持设备联网。20 秒内完成通话连接后，座机自动退出。**在此之前请不要挂断原座机**，否则会结束通话。

每次邀请只用于同一通话、同一线路和同一登录会话。取消或连接失败时，只要原话机和蜂窝线路仍在线，原通话会继续。重新尝试请重新获取转接码。服务端在收到新端的确认和音频数据后才切换通话控制与音频，保留原有蜂窝连接与录音。网页和原生客户端不能直接抢占通话。此流程不包含第三方 AirSIM、外部手机号码、自动接听或反向转接。

## 转给 SIP 座机或手机软电话

将目标分机加入该 SIM 的首轮或后备振铃组。目标分机也会参与这一轮的普通来电振铃。假设目标分机是 203，接听后按 `**203#`，等待对方接听。约 20 秒无人接听时原通话继续。

## English

Enable in-call transfers for the SIM under Devices → SIP home phone. Use RFC 4733 DTMF. In the updated web or native iOS client, open the active call with an account authorized for that line. Keep the app in the foreground and request a six-digit transfer code. Dial `**code#` on the original desk phone within 60 seconds. Accept on the destination within 20 seconds, allowing microphone and audio playback. HTTPS is required for browser microphone access. Remote sessions may need TURN.

**Stay on the desk phone until the switch completes.** A declined or timed-out invitation leaves a working source call in place. The gateway checks the call, line and receiving session and waits for WebRTC and upstream audio before moving control. The original cellular connection and any ongoing recording continue. External numbers, third-party AirSIM clients and reverse transfers are outside this flow.

For a registered SIP phone in the line's first or fallback ring group, dial the extension instead of a code, for example `**203#`. The phone also participates in ordinary incoming calls for that group.
