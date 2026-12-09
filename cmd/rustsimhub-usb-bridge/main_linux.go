//go:build linux

package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/human-agent65535/modemdeck/internal/rustsimusb"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := rustsimusb.ServeBridge(ctx, "/var/lib/nassimhub-rustsimhub-usb"); err != nil {
		fmt.Fprintln(os.Stderr, "RustSimHub USB bridge failed:", err)
		os.Exit(1)
	}
}
