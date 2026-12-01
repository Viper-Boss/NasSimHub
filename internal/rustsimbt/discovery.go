// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

const discoveryUUID = "0beeef82-8c73-4fc4-a420-28ae354ccee4"

type Candidate struct {
	MAC             string `json:"mac"`
	WiFiIP          string `json:"wifi_ip,omitempty"`
	CapacityMiB     uint16 `json:"capacity_mib,omitempty"`
	BootSlot        string `json:"boot_slot,omitempty"`
	FirmwareVersion uint16 `json:"firmware_version,omitempty"`
}

type busValue struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

// ScanCandidates refreshes BlueZ discovery for a fixed window. The listing
// exposes only devices carrying this project's versioned advertisement.
func ScanCandidates(ctx context.Context) ([]Candidate, error) {
	if runtime.GOOS != "linux" {
		return nil, errors.New("RustSimHub discovery requires BlueZ on Linux")
	}
	scan, cancelScan := context.WithTimeout(ctx, 7*time.Second)
	err := exec.CommandContext(scan, "/usr/bin/bluetoothctl", "--timeout", "5", "scan", "le").Run()
	cancelScan()
	if err != nil {
		return nil, errors.New("could not scan for RustSimHub devices")
	}
	list, cancelList := context.WithTimeout(ctx, 2*time.Second)
	defer cancelList()
	body, err := exec.CommandContext(list, "/usr/bin/bluetoothctl", "devices").Output()
	if err != nil || len(body) > 64*1024 {
		return nil, errors.New("could not list nearby Bluetooth devices")
	}
	peers := listedPeers(string(body))
	if len(peers) == 0 {
		return []Candidate{}, nil
	}
	inspect, cancelInspect := context.WithTimeout(ctx, 5*time.Second)
	defer cancelInspect()
	var workers sync.WaitGroup
	rows := make([]Candidate, len(peers))
	for worker := 0; worker < min(8, len(peers)); worker++ {
		workers.Go(func() {
			for i := worker; i < len(peers) && inspect.Err() == nil; i += min(8, len(peers)) {
				rows[i], _ = InspectCandidate(inspect, peers[i])
			}
		})
	}
	workers.Wait()
	result := make([]Candidate, 0, len(rows))
	for _, candidate := range rows {
		if candidate.MAC != "" {
			result = append(result, candidate)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].MAC < result[j].MAC })
	return result, nil
}

func listedPeers(body string) []string {
	result := make([]string, 0)
	seen := make(map[string]bool)
	for _, line := range strings.Split(body, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "Device" {
			continue
		}
		mac, err := net.ParseMAC(fields[1])
		if err == nil && len(mac) == 6 && !seen[mac.String()] {
			result = append(result, mac.String())
			seen[mac.String()] = true
			if len(result) == 64 {
				break
			}
		}
	}
	return result
}

// InspectCandidate reads one RustSimHub advertisement already known to BlueZ.
func InspectCandidate(ctx context.Context, address string) (Candidate, error) {
	if runtime.GOOS != "linux" {
		return Candidate{}, errors.New("RustSimHub discovery requires BlueZ on Linux")
	}
	mac, err := net.ParseMAC(address)
	if err != nil || len(mac) != 6 || bytes.Equal(mac, make([]byte, 6)) ||
		bytes.Equal(mac, bytes.Repeat([]byte{0xff}, 6)) {
		return Candidate{}, errors.New("enter a valid Bluetooth MAC")
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	path := "/org/bluez/hci0/dev_" + strings.ReplaceAll(strings.ToUpper(mac.String()), ":", "_")
	out, err := exec.CommandContext(ctx, "/usr/bin/busctl", "--json=short", "get-property", "org.bluez",
		path, "org.bluez.Device1", "ServiceData").Output()
	if err != nil {
		return Candidate{}, errors.New("no discovery data for this device; run a BLE scan first")
	}
	return decodeServiceData(mac.String(), out)
}

func decodeServiceData(mac string, body []byte) (Candidate, error) {
	invalid := errors.New("this Bluetooth device did not advertise valid RustSimHub discovery data")
	var property busValue
	if len(body) > 16*1024 || json.Unmarshal(body, &property) != nil || property.Type != "a{sv}" {
		return Candidate{}, invalid
	}
	var rows map[string]busValue
	if json.Unmarshal(property.Data, &rows) != nil {
		return Candidate{}, invalid
	}
	value := rows[discoveryUUID]
	// busctl serializes bytes as a JSON array of decimal numbers.
	var octets []uint8
	if value.Type != "ay" || len(value.Data) == 0 || value.Data[0] != '[' ||
		json.Unmarshal(value.Data, &octets) != nil || len(octets) != 10 || octets[0] != 1 {
		return Candidate{}, invalid
	}
	result := Candidate{
		MAC: mac, CapacityMiB: binary.BigEndian.Uint16(octets[5:7]),
		FirmwareVersion: binary.BigEndian.Uint16(octets[8:10]),
	}
	ip := netip.AddrFrom4([4]byte(octets[1:5]))
	if !ip.IsUnspecified() {
		if !ip.IsGlobalUnicast() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			return Candidate{}, invalid
		}
		result.WiFiIP = ip.String()
	}
	switch octets[7] {
	case 'A', 'B':
		result.BootSlot = string(octets[7])
	case 0:
	default:
		return Candidate{}, invalid
	}
	return result, nil
}
