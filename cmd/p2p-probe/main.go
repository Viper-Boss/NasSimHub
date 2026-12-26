// SPDX-License-Identifier: AGPL-3.0-only

// Command p2p-probe tests whether two machines on different networks can find
// each other through the BitTorrent DHT and connect directly.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/human-agent65535/modemdeck/internal/p2pprobe"
)

func main() {
	hold := flag.Duration("hold", 2*time.Minute, "打通后持续测量多久")
	wait := flag.Duration("wait", 15*time.Minute, "等待另一台机器多久")
	bootstrap := flag.String("bootstrap", "", "自定义 DHT 入口，host:port，多个用逗号分隔")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "第一台：%s\n第二台：%s [选项] 测试码\n\n选项：\n", os.Args[0], os.Args[0])
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() > 1 || *hold < time.Second || *wait < time.Second {
		flag.Usage()
		os.Exit(2)
	}
	options := p2pprobe.Options{
		Code: flag.Arg(0), Wait: *wait, Hold: *hold,
		Punch: 100 * time.Second, Prepare: 20 * time.Second, Settle: 10 * time.Second, Linger: 15 * time.Second,
		Started: func(code string) {
			fmt.Printf("\n测试码：%s\n请在另一个网络的机器上运行：\n\n    p2p-probe %s\n\n本机最多等 %s，请不要关闭。\n\n", code, code, *wait)
		},
		Log: func(format string, args ...any) {
			fmt.Printf(time.Now().Format("15:04:05 ")+format+"\n", args...)
		},
	}
	if *bootstrap != "" {
		options.Bootstrap = strings.Split(*bootstrap, ",")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	report, err := p2pprobe.Run(ctx, options)
	if errors.Is(err, context.Canceled) {
		fmt.Println("已取消")
		os.Exit(130)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "\n测试没有完成：", err)
		os.Exit(1)
	}
	fmt.Print("\n======== 测试结果 ========\n", report.Text(), "==========================\n结果里没有 IP 地址，可以直接复制给别人。\n")
}
