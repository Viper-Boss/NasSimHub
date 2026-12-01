// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/human-agent65535/modemdeck/internal/rustsimbt"
)

func run() error {
	if len(os.Args) == 3 && os.Args[1] == "inspect" {
		result, err := rustsimbt.InspectCandidate(context.Background(), os.Args[2])
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(result)
	}
	if len(os.Args) == 3 && os.Args[1] == "status" {
		return readStatus(os.Args[2])
	}
	if len(os.Args) > 2 && os.Args[1] == "status-all" {
		return readStatuses(os.Args[2:])
	}
	if len(os.Args) == 4 && os.Args[1] == "relay" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return rustsimbt.ServeHost(ctx, os.Args[3], os.Args[2])
	}
	if (len(os.Args) != 5 && len(os.Args) != 6) || (os.Args[1] != "pair" && os.Args[1] != "pair-confirmed") {
		return errors.New("usage: rustsimhub-bluetooth inspect STICK_MAC; pair or pair-confirmed STICK_MAC LINE_ID ABSOLUTE_PRIVATE_FILE [CONTAINER_SOCKET_DIRECTORY]; status ABSOLUTE_PRIVATE_FILE; status-all PRIVATE_FILE...; or relay STICK_MAC PRIVATE_SOCKET_DIRECTORY")
	}
	path := os.Args[4]
	line := os.Args[3]
	peer := os.Args[2]
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.TrimSpace(line) == "" || len(line) > 128 || strings.ContainsAny(line, "\r\n\x00") {
		return rustsimbt.ErrInvalid
	}
	parent, err := os.Lstat(filepath.Dir(path))
	if err != nil || !parent.IsDir() || parent.Mode().Perm() != 0700 {
		return errors.New("configuration directory must be private with mode 0700")
	}
	if os.Args[1] == "pair-confirmed" {
		stick, err := rustsimbt.InspectCandidate(context.Background(), peer)
		if err != nil {
			return err
		}
		if err := json.NewEncoder(os.Stderr).Encode(stick); err != nil {
			return err
		}
		peer = stick.MAC
		fmt.Fprintln(os.Stderr, "Verify this stick and enter its one-time six-digit pairing code:")
	}
	// Never put the code or secret into a command argument or output.
	lineInput, continued, err := bufio.NewReaderSize(os.Stdin, 32).ReadLine()
	if err != nil || continued || !validCode(lineInput) {
		return rustsimbt.ErrInvalid
	}
	defer clear(lineInput)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("cannot create new private configuration")
	}
	keep := false
	defer func() {
		file.Close()
		if !keep {
			_ = os.Remove(path)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	credential, err := rustsimbt.Pair(ctx, peer, string(lineInput))
	if err != nil {
		return err
	}
	config := rustsimbt.Config{Peer: peer, LineID: line, Credential: credential}
	if len(os.Args) == 6 {
		config.SocketDirectory = os.Args[5]
	}
	if err := json.NewEncoder(file).Encode(config); err != nil {
		return errors.Join(rustsimbt.ErrUnknown, err)
	}
	if err := file.Sync(); err != nil {
		return errors.Join(rustsimbt.ErrUnknown, err)
	}
	if err := file.Close(); err != nil {
		return errors.Join(rustsimbt.ErrUnknown, err)
	}
	keep = true
	return nil
}

func validCode(code []byte) bool {
	if len(code) != 6 {
		return false
	}
	for _, digit := range code {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}

func readStatus(path string) error {
	config, err := rustsimbt.LoadConfig(path)
	if err != nil {
		return err
	}
	client, err := config.NewClient()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	status, err := client.Status(ctx)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(status)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
