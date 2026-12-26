// SPDX-License-Identifier: AGPL-3.0-only
package p2pprobe

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"time"

	"github.com/human-agent65535/modemdeck/internal/btlite"
)

// NAT is what the DHT nodes' answers say about the IPv4 router.
type NAT string

const (
	NATUnknown NAT = "unknown"
	// NATOpen means the machine holds the public address itself.
	NATOpen NAT = "open"
	// NATStable means every destination sees the same public port.
	NATStable NAT = "stable"
	// NATChanging means each destination sees another port, so the port that
	// the DHT saw is useless to the other machine.
	NATChanging NAT = "changing"
)

const minimumObservers = 4

var (
	ErrNoDHT  = errors.New("连不上 BT DHT 网络：可能是网络屏蔽了 BT 或 UDP，或入口域名无法解析")
	ErrNoPeer = errors.New("等待超时，没有查到另一台机器。请确认两边用的是同一个测试码，并且同时在运行")
)

type Options struct {
	// Code joins a test. Empty creates one, reported through Started.
	Code      string
	Wait      time.Duration // for the other machine
	Punch     time.Duration // for a first answer once both are known
	Prepare   time.Duration // of Punch, opening one's own IPv4 router only
	Settle    time.Duration // for further paths after the first
	Hold      time.Duration // measuring the paths found
	Linger    time.Duration // still answering after that, for the other side
	Bootstrap []string
	Local     bool // tests only: private DHT nodes
	Started   func(code string)
	Log       func(format string, args ...any)
}

type Path struct {
	Kind           Kind
	Sent, Received int
	Median, Slow   time.Duration
}

type Report struct {
	NAT, PeerNAT          NAT
	Observers             int
	IPv6, PeerIPv6        bool
	Stored                int
	Publish, Read, Locate time.Duration // Read is zero when it failed
	PeerAge               time.Duration
	SamePublicAddress     bool
	SameIPv6Network       bool
	First                 time.Duration // until the first answer, zero if none
	Paths                 []Path
}

// Classify judges the router from what different nodes saw.
func Classify(observed []netip.AddrPort, local netip.Addr) (NAT, netip.AddrPort) {
	count := map[netip.AddrPort]int{}
	hosts := map[netip.Addr]int{}
	var best netip.AddrPort
	for _, address := range observed {
		count[address]++
		hosts[address.Addr()]++
		if count[address] > count[best] {
			best = address
		}
	}
	switch {
	case len(observed) < minimumObservers:
		return NATUnknown, best
	case count[best]*3 >= len(observed)*2:
		if best.Addr() == local {
			return NATOpen, best
		}
		return NATStable, best
	}
	// No port holds a majority. The address is still worth telling.
	for ip, n := range hosts {
		if n > hosts[best.Addr()] {
			best = netip.AddrPortFrom(ip, best.Port())
		}
	}
	return NATChanging, best
}

// source finds the address the system would use; connecting UDP sends nothing.
func source(network, destination string) netip.Addr {
	conn, err := net.Dial(network, destination)
	if err != nil {
		return netip.Addr{}
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap().WithZone("")
}

func port(conn net.PacketConn) uint16 { return conn.LocalAddr().(*net.UDPAddr).AddrPort().Port() }

func isClosed(err error) bool { return errors.Is(err, net.ErrClosed) }

func sleep(ctx context.Context, wait time.Duration) error {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// Run performs one test. The report is meaningful up to the step that failed.
func Run(ctx context.Context, o Options) (Report, error) {
	var report Report
	creator := o.Code == ""
	if creator {
		o.Code = NewCode()
	}
	secret, err := parseCode(o.Code)
	if err != nil {
		return report, err
	}
	k := deriveKeys(secret, creator)

	v4, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		return report, fmt.Errorf("打开 UDP 端口: %w", err)
	}
	defer v4.Close()
	l := &link{keys: k, v4: v4, pending: map[uint64]sent{}}
	local4 := source("udp4", "192.0.2.1:9")
	local6 := source("udp6", "[2001:db8::1]:9")
	if local6.IsValid() && KindOf(local6) == IPv6 {
		if v6, err := net.ListenPacket("udp6", "[::]:0"); err == nil {
			defer v6.Close()
			l.v6 = v6
			report.IPv6 = true
			go l.readV6()
		}
	}
	// One socket for the DHT and for the other machine: the public port the
	// DHT nodes report is only worth telling if it is the one used.
	node := btlite.NewNode(v4, o.Bootstrap, o.Local, l.receive)

	o.Log("正在加入 BT DHT 网络…")
	own := [32]byte(k.sign.Public().(ed25519.PublicKey))
	for try := 0; try < 3; try++ {
		_, err = node.Get(ctx, own, fmt.Sprint(itemSalt, try))
		if ctx.Err() != nil {
			return report, ctx.Err()
		}
		if len(node.Observed()) >= minimumObservers {
			break
		}
	}
	if err != nil && len(node.Observed()) == 0 {
		return report, ErrNoDHT
	}

	var sequence int64
	var published record
	publish := func() error {
		nat, public := Classify(node.Observed(), local4)
		report.NAT, report.Observers = nat, len(node.Observed())
		next := record{Issued: time.Now().Unix(), NAT: nat}
		if public.IsValid() {
			next.Candidates = append(next.Candidates, public)
		}
		if l.v6 != nil {
			next.Candidates = append(next.Candidates, netip.AddrPortFrom(local6, port(l.v6)))
		}
		if local4.IsValid() && local4 != public.Addr() {
			next.Candidates = append(next.Candidates, netip.AddrPortFrom(local4, port(v4)))
		}
		sequence = max(sequence+1, next.Issued)
		item, err := k.item(next, sequence)
		if err != nil {
			return err
		}
		start := time.Now()
		stored, err := node.Put(ctx, item)
		if err != nil || stored == 0 {
			return ErrNoDHT
		}
		report.Stored, report.Publish = stored, time.Since(start)
		published = next
		return nil
	}
	for try := 0; ; try++ {
		if err = publish(); err == nil {
			break
		}
		if try == 2 || sleep(ctx, 2*time.Second) != nil {
			return report, err
		}
	}
	o.Log("本机地址已加密发布到 %d 个节点，用时 %.1f 秒", report.Stored, report.Publish.Seconds())
	if creator && o.Started != nil {
		o.Started(o.Code)
	}

	// How long a machine that knows nothing yet needs to find a record.
	read := make(chan time.Duration, 1)
	go func() { read <- coldRead(ctx, own, o) }()

	waitCtx, cancel := context.WithTimeout(ctx, o.Wait)
	defer cancel()
	start, last := time.Now(), time.Now()
	var peer record
	for {
		if item, err := node.Get(waitCtx, k.peer, itemSalt); err == nil && item != nil {
			if peer, err = k.record(item); err == nil {
				break
			}
		}
		_, public := Classify(node.Observed(), local4)
		if time.Since(last) > 3*time.Minute || len(published.Candidates) > 0 && public.IsValid() &&
			KindOf(published.Candidates[0].Addr()) == IPv4 && public.Addr() != published.Candidates[0].Addr() {
			_ = publish()
			last = time.Now()
		}
		if sleep(waitCtx, 3*time.Second) != nil {
			if ctx.Err() != nil {
				return report, ctx.Err()
			}
			return report, ErrNoPeer
		}
	}
	report.Locate = time.Since(start)
	report.PeerNAT = peer.NAT
	report.PeerAge = time.Since(time.Unix(peer.Issued, 0))
	for _, address := range peer.Candidates {
		l.add(address)
		if address.Addr().Is6() {
			report.PeerIPv6 = true
			report.SameIPv6Network = report.SameIPv6Network || l.v6 != nil && prefix64(address.Addr()) == prefix64(local6)
		}
		for _, mine := range published.Candidates {
			if address.Addr() == mine.Addr() && KindOf(address.Addr()) == IPv4 {
				report.SamePublicAddress = true
			}
		}
	}

	o.Log("已查到另一台机器，正在打洞，最多 %d 秒…", int(o.Punch.Seconds()))
	start = time.Now()
	deadline := start.Add(o.Punch)
	for time.Now().Before(deadline) {
		if report.First == 0 && len(l.working()) > 0 && l.bothReady() {
			report.First = time.Since(start)
			o.Log("收到第一个回应，用时 %.1f 秒，再等几秒看其他线路…", report.First.Seconds())
			settle := time.Now()
			if prepared := start.Add(o.Prepare); prepared.After(settle) {
				settle = prepared // IPv4 has not had its chance yet
			}
			if settle = settle.Add(o.Settle); settle.Before(deadline) {
				deadline = settle
			}
		}
		preparing := time.Since(start) < o.Prepare && !l.bothReady()
		for _, address := range l.addresses() {
			if preparing && KindOf(address.Addr()) == IPv4 {
				l.prepare(address)
			} else {
				l.ping(address, false)
			}
		}
		if err := sleep(ctx, 300*time.Millisecond); err != nil {
			return report, err
		}
	}

	if found := l.working(); len(found) > 0 {
		o.Log("开始测量连接是否稳定，约 %s…", o.Hold)
		until := time.Now().Add(o.Hold)
		interval := min(time.Second, max(o.Hold/20, 10*time.Millisecond))
		for time.Now().Before(until) {
			for _, address := range found {
				l.ping(address, true)
			}
			if err := sleep(ctx, interval); err != nil {
				return report, err
			}
		}
		// Late answers, and the other side, which may have started later.
		_ = sleep(ctx, o.Linger)
		for _, kind := range []Kind{IPv6, IPv4, LAN} {
			if address, ok := found[kind]; ok {
				report.Paths = append(report.Paths, l.result(address))
			}
		}
	}
	select {
	case report.Read = <-read:
	case <-ctx.Done():
	}
	return report, nil
}

func prefix64(address netip.Addr) netip.Prefix {
	prefix, _ := address.Prefix(64)
	return prefix
}

func coldRead(ctx context.Context, key [32]byte, o Options) time.Duration {
	conn, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		return 0
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	start := time.Now()
	item, err := btlite.NewNode(conn, o.Bootstrap, o.Local, nil).Get(ctx, key, itemSalt)
	if err != nil || item == nil {
		return 0
	}
	return time.Since(start)
}
