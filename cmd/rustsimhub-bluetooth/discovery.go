// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"time"
)

const discoveryUUID = "0beeef82-8c73-4fc4-a420-28ae354ccee4"

type candidate struct {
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

func inspectCandidate(address string) error {
	result, err := readCandidate(address)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}

func readCandidate(address string) (candidate, error) {
	mac, err := net.ParseMAC(address)
	if err != nil || len(mac) != 6 || bytes.Equal(mac, make([]byte, 6)) ||
		bytes.Equal(mac, bytes.Repeat([]byte{0xff}, 6)) {
		return candidate{}, errors.New("enter a valid Bluetooth MAC")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	path := "/org/bluez/hci0/dev_" + strings.ReplaceAll(strings.ToUpper(mac.String()), ":", "_")
	out, err := exec.CommandContext(ctx, "/usr/bin/busctl", "--json=short", "get-property", "org.bluez",
		path, "org.bluez.Device1", "ServiceData").Output()
	if err != nil {
		return candidate{}, errors.New("no discovery data for this device; run a BLE scan first")
	}
	return decodeServiceData(mac.String(), out)
}

func decodeServiceData(mac string, body []byte) (candidate, error) {
	invalid := errors.New("this Bluetooth device did not advertise valid RustSimHub discovery data")
	var property busValue
	if len(body) > 16*1024 || json.Unmarshal(body, &property) != nil || property.Type != "a{sv}" {
		return candidate{}, invalid
	}
	var rows map[string]busValue
	if json.Unmarshal(property.Data, &rows) != nil {
		return candidate{}, invalid
	}
	value := rows[discoveryUUID]
	// busctl serializes bytes as a JSON array of decimal numbers.
	var octets []uint8
	if value.Type != "ay" || len(value.Data) == 0 || value.Data[0] != '[' ||
		json.Unmarshal(value.Data, &octets) != nil || len(octets) != 10 || octets[0] != 1 {
		return candidate{}, invalid
	}
	result := candidate{
		MAC: mac, CapacityMiB: binary.BigEndian.Uint16(octets[5:7]),
		FirmwareVersion: binary.BigEndian.Uint16(octets[8:10]),
	}
	ip := netip.AddrFrom4([4]byte(octets[1:5]))
	if !ip.IsUnspecified() {
		if !ip.IsGlobalUnicast() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			return candidate{}, invalid
		}
		result.WiFiIP = ip.String()
	}
	switch octets[7] {
	case 'A', 'B':
		result.BootSlot = string(octets[7])
	case 0:
	default:
		return candidate{}, invalid
	}
	return result, nil
}
