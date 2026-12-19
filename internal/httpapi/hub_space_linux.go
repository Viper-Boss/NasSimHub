package httpapi

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

func hubHostMetrics(dir string) (*float64, *float64, *float64) {
	mem, _ := os.ReadFile("/proc/meminfo")
	var storage *float64
	var fs unix.Statfs_t
	if dir != "" && unix.Statfs(dir, &fs) == nil && fs.Blocks > 0 && fs.Bfree <= fs.Blocks && fs.Bavail <= fs.Bfree {
		// Data available to a non-root account excludes reserved blocks (like df).
		used := fs.Blocks - fs.Bfree
		if used+fs.Bavail > 0 {
			pct := float64(used) * 100 / float64(used+fs.Bavail)
			storage = &pct
		}
	}
	return hubHostTemperature("/sys/class/thermal"), hubHostMemory(string(mem)), storage
}

func hubHostMemory(info string) *float64 {
	var total, available uint64
	found := false
	for _, line := range strings.Split(info, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 3 || fields[2] != "kB" {
			continue
		}
		v, e := strconv.ParseUint(fields[1], 10, 64)
		if e != nil {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			total = v
		case "MemAvailable:":
			available = v
			found = true
		}
	}
	if !found || total == 0 || available > total {
		return nil
	}
	used := 100 * float64(total-available) / float64(total)
	return &used
}

func hubHostTemperature(root string) *float64 {
	var hottest *float64
	zones, _ := filepath.Glob(filepath.Join(root, "thermal_zone[0-9]*"))
	for _, dir := range zones {
		kind, _ := os.ReadFile(filepath.Join(dir, "type"))
		name := strings.ToLower(strings.TrimSpace(string(kind)))
		if !strings.HasPrefix(name, "cpu") && !strings.HasPrefix(name, "soc") && name != "x86_pkg_temp" {
			continue
		}
		data, _ := os.ReadFile(filepath.Join(dir, "temp"))
		raw, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 32)
		if err != nil || raw < -50000 || raw > 150000 {
			continue
		}
		celsius := float64(raw) / 1000
		if hottest == nil || celsius > *hottest {
			hottest = &celsius
		}
	}
	return hottest
}

func hubSpace(dir string, need int64) bool {
	var fs unix.Statfs_t
	return need >= 0 && unix.Statfs(dir, &fs) == nil && uint64(fs.Bavail)*uint64(fs.Bsize) > uint64(need)+(512<<20)
}
