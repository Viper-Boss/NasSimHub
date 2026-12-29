# 家庭电话验收

适用范围为 NasSimHub 路线图 #99 第 13 至 22 项。开发测试采用隔离的本机 Asterisk、回环 SIP 客户端和模拟蜂窝线路。使用合成语音帧，不需要外线、真实 SIM 或生产账号。

## 本地复验

在安装了 Asterisk、Go 和 Opus 开发库的 Linux 测试环境，从仓库根目录执行下列命令。请勿在正在承担家庭通话的交换机上运行集成脚本。

```sh
export PATH="/usr/sbin:$PATH"
bash scripts/test-sip-asterisk.sh
go test -race ./internal/auth ./internal/calllease ./internal/callmedia ./internal/httpapi ./internal/recording ./internal/rustsimbt ./internal/siphub ./internal/webpush
go test -count=3 ./internal/httpapi -run TestSIPHandoffHTTPWebRTC
go test ./...
go vet ./...
node --test ios-client/tests/native-shell.test.mjs
(cd web && npm run typecheck && npm run typecheck:sidecar && npm run lint && npm run test:contracts && npm run test:runtime && npm run build)
```

| 场景 | 本轮结果 | 范围 |
| --- | --- | --- |
| 分机注册、错误密码、201 呼叫 202、双方挂断 | 通过 | 本机 Asterisk，双向 RTP 各 40 帧 |
| 选择 SIM、双路同时通话、同响抢接、超时转后备组 | 通过 | Asterisk 接入两路模拟 SIM，未接听分机收到取消 |
| 咨询后返回、转至 203、反向转回 201 | 通过 | 验证转接前后各线路音频隔离，目标拒接后原端保留控制权 |
| 模拟 SIM B 突然掉线、分机释放后重拨 | 通过 | 不影响仍在使用的 SIM A |
| 座机媒体、网页间接力、保持恢复、接力后返回座机 | 通过 | 独立 HTTP 与 WebRTC 回环测试，检查 RTP、Opus、PCM 和录音订阅，未使用真实手机 |
| 四路同时来电、抢接、录音归属 | 通过 | 模拟四路设备、每路八个控制端竞争和四路录音写入分别测试 |
| 分时路由、信箱收件人权限、清理、通知 | 通过 | 规则、接口、浏览器组件与推送逻辑，未验证实际推送到达 |
| 音频设备与权限变化 | 通过 | Chromium 模拟麦克风、试音、撤销权限，设备拔出由自动化模拟 |

## 留待实机验证

- [ ] 在两部实体话机上核对注册、同响停铃、分时规则和转接，记录分机型号及配置版本。
- [ ] 用两张明确允许互拨的测试 SIM 检查呼入、呼出、回铃、双向听音、保持切换、忙线和异常挂断。记录运营商承载，勿保存真实号码。
- [ ] 在获准录音的测试通话中核对回放、线路归属、信箱通知到达、收件人权限和删除。
- [ ] 使用 Xcode 构建 iOS 客户端，验证后台切前台、麦克风和接力。使用真实耳机测试拔插和设备恢复。
- [ ] N1 配对后单独重复实机验证，记录本机结果。

Local checks cover a real loopback PBX with simulated cellular legs and separate WebRTC, recording and UI tests. Carrier service, physical phones, iOS builds, real audio quality and the N1 remain outside this run.
