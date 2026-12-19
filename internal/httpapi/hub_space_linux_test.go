package httpapi

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHostCPUWindow(t *testing.T) {
	var w cpuWindow
	now := time.Now()
	if w.measure("cpu 10 0 10 80 0 0 0 0 8", now) != nil {
		t.Fatal("first sample must be unknown")
	}
	p := w.measure("cpu 20 0 20 160 0 0 0 0 17", now.Add(time.Second))
	if p == nil || *p < 19.99 || *p > 20.01 {
		t.Fatal("invalid CPU delta")
	}
	if w.measure("cpu 1 0 0 0", now.Add(2*time.Second)) != nil {
		t.Fatal("counter reset")
	}
}
func TestHubHostIndependentOfModem(t *testing.T) {
	root := t.TempDir()
	if hubHostTemperature(root) != nil || hubHostMemory("MemTotal: 6 kB") != nil || hubHostMemory("MemTotal: 6 kB\nMemAvailable: 7 kB") != nil {
		t.Fatal("missing data should stay unknown")
	}
	if usage := hubHostMemory("MemTotal: 4000 kB\nMemFree: 100 kB\nMemAvailable: 1500 kB\n"); usage == nil || *usage != 62.5 {
		t.Fatal("used memory")
	}
	for _, v := range [][3]string{{"0", "cpu-thermal", "47000"}, {"1", "battery", "63000"}, {"2", "soc-thermal", "48500"}, {"3", "cpu", "-273150"}} {
		dir := filepath.Join(root, "thermal_zone"+v[0])
		if e := os.Mkdir(dir, 0700); e != nil {
			t.Fatal(e)
		}
		for i, k := range []string{"type", "temp"} {
			if e := os.WriteFile(filepath.Join(dir, k), []byte(v[i+1]+"\n"), 0600); e != nil {
				t.Fatal(e)
			}
		}
	}
	if v := hubHostTemperature(root); v == nil || *v != 48.5 {
		t.Fatal("expected highest CPU or SoC sensor")
	}
	_, _, disk := hubHostMetrics(root)
	if disk == nil || *disk < 0 || *disk > 100 {
		t.Fatal("application volume")
	}
	if _, _, missing := hubHostMetrics(filepath.Join(root, "absent")); missing != nil {
		t.Fatal("unavailable volume")
	}
}
