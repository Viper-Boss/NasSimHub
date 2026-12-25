// SPDX-License-Identifier: AGPL-3.0-only
package p2pprobe

import (
	"fmt"
	"strings"
	"time"
)

func (n NAT) text() string {
	switch n {
	case NATOpen:
		return "没有 NAT，本机就有公网 IPv4"
	case NATStable:
		return "端口固定，适合打洞"
	case NATChanging:
		return "端口随目标变化（对称型），IPv4 很难打洞"
	}
	return "没测出来，回答的 DHT 节点太少"
}

func (r Report) direct() bool {
	for _, p := range r.Paths {
		if p.Kind != LAN && p.Received > 0 {
			return true
		}
	}
	return false
}

func (r Report) sameNetwork() bool { return r.SamePublicAddress || r.SameIPv6Network }

func (r Report) verdict() string {
	switch {
	case r.direct() && r.sameNetwork():
		return "能通，但两台机器像在同一个网络里，这个结果说明不了跨网络能不能直连。请换到不同网络再测。"
	case r.direct():
		return "可以直连，不需要中转。"
	case len(r.Paths) > 0:
		return "只在内网或 VPN 地址上通了，没有打通公网直连。"
	case r.PeerAge > 10*time.Minute:
		return "没有打通。另一台的地址是较早前发布的，它可能已经退出，请重新生成测试码再试。"
	case r.NAT == NATChanging && r.PeerNAT == NATChanging && !(r.IPv6 && r.PeerIPv6):
		return "没有打通。两边路由器都会变换端口，又没有双方可用的 IPv6，需要中转。"
	case r.IPv6 && r.PeerIPv6:
		return "没有打通。两边都有 IPv6，可能是路由器或系统防火墙拦截了 UDP。"
	}
	return "没有打通，需要中转。"
}

// Text is the summary to pass on. It contains no address.
func (r Report) Text() string {
	yes := map[bool]string{true: "有", false: "没有"}
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	line("结论：%s", r.verdict())
	line("")
	line("发布地址：%d 个节点接收，用时 %.1f 秒", r.Stored, r.Publish.Seconds())
	if r.Read > 0 {
		line("从零查到地址：%.1f 秒", r.Read.Seconds())
	} else {
		line("从零查到地址：失败")
	}
	line("等到另一台：%.0f 秒（含等待对方启动）", r.Locate.Seconds())
	line("本机 IPv4：%s（%d 个节点作证）", r.NAT.text(), r.Observers)
	line("对方 IPv4：%s", r.PeerNAT.text())
	line("公网 IPv6：本机%s，对方%s", yes[r.IPv6], yes[r.PeerIPv6])
	if r.First > 0 {
		line("打洞用时：%.1f 秒", r.First.Seconds())
	}
	names := map[Kind]string{IPv6: "IPv6 直连", IPv4: "IPv4 直连", LAN: "内网或 VPN"}
	for _, p := range r.Paths {
		loss := 100 * float64(p.Sent-p.Received) / float64(max(p.Sent, 1))
		line("%s：延迟 %.1f 毫秒，较慢时 %.1f 毫秒，丢包 %.1f%%（%d/%d）", names[p.Kind],
			float64(p.Median.Microseconds())/1000, float64(p.Slow.Microseconds())/1000, loss, p.Sent-p.Received, p.Sent)
	}
	return b.String()
}
