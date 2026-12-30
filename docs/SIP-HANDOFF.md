# 在座机、网页和 iPhone 之间接力通话

## 座机转网页或原生 iOS

1. 在设备 → SIP 家庭电话中，为对应 SIM 线路开启通话中转接并保存。默认关闭。座机使用 RFC 4733 按键。
2. 用有权使用该线路的账号，在新版网页或新版 iOS 客户端打开这通正在进行的电话，选择接收座机转接。保持页面在前台。网页需要 HTTPS 和麦克风权限。远程连接还需要可用的 TURN 配置。
3. 在 60 秒内，在原座机连按两次星号，输入目标端显示的六位码，再按井号。请核对线路和目标设备，不要使用陌生人提供的码。
4. 邀请发出后，在目标设备上点接听，允许麦克风和音频播放，保持设备联网。20 秒内完成通话连接后，座机自动退出。**在此之前请不要挂断原座机**，否则会结束通话。

每次邀请只用于同一通话、同一线路和同一登录会话。取消或连接失败时，只要原话机和蜂窝线路仍在线，原通话会继续。重新尝试请重新获取接力码。服务端在收到新端的确认和音频数据后才切换通话控制与音频，保留原有蜂窝连接与录音。网页和原生客户端不能直接抢占通话。此流程不包含第三方 AirSIM、外部手机号码或自动接听。

## 从网页或 iPhone 发起

- **转到座机**　在已接通的通话中点「转接」，输入该线路首轮或后备组的分机号。分机号为 3 至 4 位，首位为 1 至 8。线路需开启通话中转接。等待分机接听，最多 20 秒。拒接或无人接听时，原端仍可继续。
- **转到网页或手机**　先在原端开启接力窗口，再在另一台已登录且有线路权限的设备上打开本通话，获取接力码。原端只输入六位数字并邀请，目标端确认接听。开启窗口有效期 90 秒，接力码有效期最长 60 秒，邀请发出后需在 20 秒内接通。原端断线重连后请重新发起。
- **结果未确认**　先查看当前通话控制权。网络中断时，另一端可能已完成交接。请勿重复拨号或用挂断按钮取消邀请。

## 网页保持与跨卡切换

通话中另一张 SIM 收到来电时，先点「保持通话」，再选来电并接听。切换到已保持的通话时，系统先保持当前通话，再恢复目标。若恢复失败，请查看两条线路并手动恢复需要的一通。

保持仅暂停当前网页的双向音频。蜂窝通话仍在进行，可能继续计费，已启用的录音仍可继续。保持期间请保留网页在线，避免控制权超时。此功能不为同一张 SIM 开通运营商呼叫等待。不同设备可以分别接听不同 SIM，同一通电话只允许一个控制端。

## 转给 SIP 座机或手机软电话

将目标分机加入该 SIM 的首轮或后备振铃组。目标分机也会参与这一轮的普通来电振铃。假设目标分机是 203，接听后按 `**203#`，等待对方接听。约 20 秒无人接听时原通话继续。

## English

Enable in-call transfers for the SIM under Devices → SIP home phone. Use RFC 4733 DTMF. In the updated web or native iOS client, open the active call with an account authorized for that line. Keep the app in the foreground and request a six-digit transfer code. Dial `**code#` on the original desk phone within 60 seconds. Accept on the destination within 20 seconds, allowing microphone and audio playback. HTTPS is required for browser microphone access. Remote sessions may need TURN.

**Stay on the desk phone until the switch completes.** A declined or timed-out invitation leaves a working source call in place. The gateway checks the call, line and receiving session and waits for WebRTC and upstream audio before moving control. The original cellular connection and any ongoing recording continue. External numbers and third-party AirSIM clients are outside this flow.

From the web or iOS app, choose Transfer and enter an eligible desk extension. To move to another signed-in web or mobile session, open a transfer window, request the code at the destination, enter just the six digits at the source and accept at the destination. Reconnects require a fresh invitation. If the result is uncertain, check who owns the call before taking another action.

On the web, hold pauses local audio while the cellular call remains connected and potentially billable. Keep the page open. Answer a second SIM explicitly. Switching parks the current call first. If the switch is interrupted, check both lines and resume the desired call. Same-SIM carrier call waiting is outside this feature.

For a registered SIP phone in the line's first or fallback ring group, dial the extension instead of a code, for example `**203#`. The phone also participates in ordinary incoming calls for that group.
