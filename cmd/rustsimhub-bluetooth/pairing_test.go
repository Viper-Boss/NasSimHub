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
