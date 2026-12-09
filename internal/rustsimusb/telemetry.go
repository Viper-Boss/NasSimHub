package rustsimusb

import (
	"encoding/json"
	"net/netip"
)

// Telemetry carries the finite, signed runtime projection. A missing reading
// stays absent even if an earlier scan had a value for the same device.
type Telemetry struct {
	Schema          uint8        `json:"schema"`
	FirmwareEpoch   *uint64      `json:"firmware_epoch,omitempty"`
	System          SystemStatus `json:"system"`
	WiFi            *WiFiStatus  `json:"wifi,omitempty"`
	Cellular        *Cellular    `json:"cellular,omitempty"`
	MobileData      *MobileData  `json:"mobile_data,omitempty"`
	SMSStorage      SMSStorage   `json:"sms_storage"`
	VoicePreference string       `json:"voice_preference,omitempty"`
}

type SystemStatus struct {
	FirmwareVersion string   `json:"firmware_version,omitempty"`
	OS              string   `json:"os,omitempty"`
	Kernel          string   `json:"kernel,omitempty"`
	CPUCores        *uint64  `json:"cpu_cores,omitempty"`
	CPUBusy         *uint64  `json:"cpu_busy_ticks,omitempty"`
	CPUTotal        *uint64  `json:"cpu_total_ticks,omitempty"`
	Load            *float64 `json:"load_1m,omitempty"`
	MemoryTotal     *uint64  `json:"memory_total_bytes,omitempty"`
	MemoryAvailable *uint64  `json:"memory_available_bytes,omitempty"`
	StorageTotal    *uint64  `json:"storage_total_bytes,omitempty"`
	StorageFree     *uint64  `json:"storage_free_bytes,omitempty"`
	DataTotal       *uint64  `json:"data_storage_total_bytes,omitempty"`
	DataFree        *uint64  `json:"data_storage_free_bytes,omitempty"`
	Temperature     *float64 `json:"temperature_c,omitempty"`
	Uptime          *uint64  `json:"uptime_seconds,omitempty"`
}

type WiFiStatus struct {
	Interface string       `json:"interface,omitempty"`
	Connected *bool        `json:"connected,omitempty"`
	IPv4      *netip.Addr  `json:"ipv4,omitempty"`
	IPv6      []netip.Addr `json:"ipv6,omitempty"`
}

type Cellular struct {
	Radio struct {
		Operator     string   `json:"operator,omitempty"`
		OperatorCode string   `json:"operator_code,omitempty"`
		Registration string   `json:"registration,omitempty"`
		State        string   `json:"state,omitempty"`
		Percent      *float64 `json:"signal_percent,omitempty"`
	} `json:"radio"`
	Signal struct {
		Technology string   `json:"technology,omitempty"`
		RSRP       *float64 `json:"rsrp,omitempty"`
		RSRQ       *float64 `json:"rsrq,omitempty"`
		SINR       *float64 `json:"sinr,omitempty"`
		RSSI       *float64 `json:"rssi,omitempty"`
	} `json:"signal"`
	Usage struct {
		TotalBytes *uint64 `json:"total_bytes,omitempty"`
		Start      string  `json:"period_start,omitempty"`
		End        string  `json:"period_end,omitempty"`
		Uncertain  *bool   `json:"uncertain,omitempty"`
	} `json:"usage"`
}

type MobileData struct {
	Connected *bool        `json:"connected,omitempty"`
	IPv4      []netip.Addr `json:"ipv4,omitempty"`
	IPv6      []netip.Addr `json:"ipv6,omitempty"`
}

type SMSStorage struct {
	Used  *uint64 `json:"used_slots,omitempty"`
	Total *uint64 `json:"total_slots,omitempty"`
}

func decodeTelemetry(raw string) (*Telemetry, error) {
	var reading Telemetry
	if len(raw) > 2048 || json.Unmarshal([]byte(raw), &reading) != nil || reading.Schema != 1 {
		return nil, ErrProof
	}
	if reading.VoicePreference != "" && reading.VoicePreference != "independent" && reading.VoicePreference != "nassimhub" {
		return nil, ErrProof
	}
	return &reading, nil
}
