package httpapi

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

func hubHostMetrics(dir string) (*float64, *float64, *float64) {
	s := hostResources(dir)
	return s.Temp, s.RAM, s.Disk
}

func hostResources(dir string) *hostSample {
	mem, _ := os.ReadFile("/proc/meminfo")
	s := &hostSample{Temp: hubHostTemperature("/sys/class/thermal")}
	s.RAM, s.Total, s.Free = hostMemoryBytes(string(mem))
	var fs unix.Statfs_t
	if dir != "" && unix.Statfs(dir, &fs) == nil && fs.Blocks > 0 && fs.Bfree <= fs.Blocks && fs.Bavail <= fs.Bfree {
		// Data available to a non-root account excludes reserved blocks (like df).
		used := fs.Blocks - fs.Bfree
		if used+fs.Bavail > 0 {
			pct := float64(used) * 100 / float64(used+fs.Bavail)
			s.Disk = &pct
			s.Capacity = (used + fs.Bavail) * uint64(fs.Bsize)
			s.Available = fs.Bavail * uint64(fs.Bsize)
		}
	}
	return s
}

func hubHostMemory(info string) *float64 { pct, _, _ := hostMemoryBytes(info); return pct }
func hostMemoryBytes(info string) (*float64, uint64, uint64) {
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
		return nil, 0, 0
	}
	used := 100 * float64(total-available) / float64(total)
	return &used, total * 1024, available * 1024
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

type cpuWindow struct {
	sync.Mutex
	last        time.Time
	idle, total uint64
	percent     *float64
}

var systemCPU cpuWindow

func (w *cpuWindow) measure(raw string, now time.Time) *float64 {
	line, _, _ := strings.Cut(raw, "\n")
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return nil
	}
	var total, idle uint64
	// Linux guest ticks are included in user and nice.
	for i, v := range fields[1:min(len(fields), 9)] {
		ticks, e := strconv.ParseUint(v, 10, 64)
		if e != nil {
			return nil
		}
		total += ticks
		if i == 3 || i == 4 {
			idle += ticks
		}
	}
	w.Lock()
	defer w.Unlock()
	if now.Sub(w.last) < 250*time.Millisecond {
		return w.percent
	}
	w.percent = nil
	if !w.last.IsZero() && total > w.total && idle >= w.idle && idle-w.idle <= total-w.total {
		p := 100 * (1 - float64(idle-w.idle)/float64(total-w.total))
		w.percent = &p
	}
	w.last, w.idle, w.total = now, idle, total
	return w.percent
}
func readHostSample(dir string) *hostSample {
	s := hostResources(dir)
	b, _ := os.ReadFile("/proc/stat")
	s.Cores = strings.Count(string(b), "\ncpu")
	s.CPU = systemCPU.measure(string(b), time.Now())
	// The first page load also needs a delta, even before the next dashboard poll.
	if s.CPU == nil && s.Cores > 0 {
		time.Sleep(270 * time.Millisecond)
		b, _ = os.ReadFile("/proc/stat")
		s.CPU = systemCPU.measure(string(b), time.Now())
	}
	var info unix.Sysinfo_t
	if unix.Sysinfo(&info) == nil {
		s.Uptime = int64(info.Uptime)
	}
	return s
}

func hubSpace(dir string, need int64) bool {
	var fs unix.Statfs_t
	return need >= 0 && unix.Statfs(dir, &fs) == nil && uint64(fs.Bavail)*uint64(fs.Bsize) > uint64(need)+(512<<20)
}
