// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"sync"
	"time"

	"github.com/human-agent65535/modemdeck/internal/rustsimbt"
)

const maxClassicPeers = 7

type statusProbe struct {
	lineID string
	read   func(context.Context) (rustsimbt.LineStatus, error)
}

type statusResult struct {
	LineID string                `json:"line_id"`
	Status *rustsimbt.LineStatus `json:"status,omitempty"`
	Error  string                `json:"error,omitempty"`
}

func readStatuses(paths []string) error {
	if len(paths) == 0 || len(paths) > maxClassicPeers {
		return errors.New("status-all requires between one and seven peer configurations")
	}
	probes := make([]statusProbe, 0, len(paths))
	lines, peers, relays := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, path := range paths {
		config, err := rustsimbt.LoadConfig(path)
		if err != nil {
			return err
		}
		mac, err := net.ParseMAC(config.Peer)
		if err != nil || len(mac) != 6 {
			return errors.New("status-all requires the Classic Bluetooth address of each peer")
		}
		address := mac.String()
		if lines[config.LineID] || peers[address] || (config.SocketDirectory != "" && relays[config.SocketDirectory]) {
			return errors.New("status-all requires separate line IDs, peer addresses and relay paths")
		}
		client, err := config.NewClient()
		if err != nil {
			return err
		}
		lines[config.LineID], peers[address], relays[config.SocketDirectory] = true, true, true
		probes = append(probes, statusProbe{lineID: config.LineID, read: client.Status})
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	results := probeStatuses(ctx, probes)
	if err := json.NewEncoder(os.Stdout).Encode(results); err != nil {
		return err
	}
	for _, result := range results {
		if result.Error != "" {
			return errors.New("at least one Bluetooth peer did not return a status")
		}
	}
	return nil
}

func probeStatuses(ctx context.Context, probes []statusProbe) []statusResult {
	results := make([]statusResult, len(probes))
	var pending sync.WaitGroup
	for i, probe := range probes {
		pending.Go(func() {
			result := statusResult{LineID: probe.lineID}
			status, err := probe.read(ctx)
			if err != nil {
				result.Error = "unavailable"
				if errors.Is(err, rustsimbt.ErrDenied) {
					result.Error = "denied"
				}
			} else {
				result.Status = &status
			}
			results[i] = result
		})
	}
	pending.Wait()
	return results
}
