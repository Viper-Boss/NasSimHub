// SPDX-License-Identifier: AGPL-3.0-only
package main

import "testing"

func TestPairingCodeIsExactlySixASCIIDigits(t *testing.T) {
	for code, want := range map[string]bool{"000042": true, "123456": true, "12345": false, "1234567": false, "12 456": false, "12ab56": false, "１２３": false} {
		if validCode([]byte(code)) != want {
			t.Errorf("unexpected result for the synthetic code %q", code)
		}
	}
}

func TestDecodeRustSimHubDiscovery(t *testing.T) {
	mac := "02:01:02:03:04:05"
	busData := func(payload string) []byte {
		return []byte(`{"type":"a{sv}","data":{"` + discoveryUUID + `":{"type":"ay","data":` + payload + `}}}`)
	}
	got, err := decodeServiceData(mac, busData("[1,192,168,1,42,14,144,66,0,132]"))
	if err != nil || got != (candidate{MAC: mac, WiFiIP: "192.168.1.42", CapacityMiB: 3728, BootSlot: "B", FirmwareVersion: 132}) {
		t.Fatalf("candidate = %+v, %v", got, err)
	}
	unknown, err := decodeServiceData(mac, busData("[1,0,0,0,0,0,0,0,0,0]"))
	if err != nil || unknown != (candidate{MAC: mac}) {
		t.Fatalf("unknown fields = %+v, %v", unknown, err)
	}
	for _, payload := range []string{
		"[2,0,0,0,0,0,0,0,0,0]",
		"[1,0,0,0,0,0,0,90,0,0]",
		"[1,127,0,0,1,0,0,0,0,0]",
		"[1,0]",
		"\"AQAAAAAAAAAAAA==\"",
	} {
		if _, err := decodeServiceData(mac, busData(payload)); err == nil {
			t.Fatalf("accepted invalid discovery payload %s", payload)
		}
	}
}
