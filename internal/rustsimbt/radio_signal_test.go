// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"encoding/json"
	"testing"

	"github.com/human-agent65535/modemdeck/internal/agentclient"
)

func TestRadioSignal(t *testing.T) {
	for _, tc := range []struct {
		body  string
		known bool
		value uint32
		dbm   bool
	}{
		{`{"signal_percent":81}`, true, 81, false},
		{`{"signal_percent":0}`, true, 0, false},
		{`{"signal_percent":100}`, true, 100, false},
		{`{"signal_percent":-1}`, false, 0, false},
		{`{"signal_percent":101,"signal_dbm":-90}`, false, 0, true},
		{`{"signal_dbm":-90}`, false, 0, true},
		{`{}`, false, 0, false},
	} {
		var status LineStatus
		if err := json.Unmarshal([]byte(tc.body), &status); err != nil {
			t.Fatal(err)
		}
		var line agentclient.Line
		applyRadioSignal(&line, status)
		if line.SignalQualityKnown != tc.known || line.SignalQualityRecent != tc.known || line.SignalQuality != tc.value {
			t.Errorf("unexpected quality for %s", tc.body)
		}
		if line.SignalMetricsRecent != tc.dbm || (line.SignalDBM != nil) != tc.dbm || (tc.dbm && *line.SignalDBM != -90) {
			t.Errorf("unexpected dBm for %s", tc.body)
		}
	}
}
