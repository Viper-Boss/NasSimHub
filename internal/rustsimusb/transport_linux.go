//go:build linux

package rustsimusb

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"go.bug.st/serial"
	"go.bug.st/serial/enumerator"
)

var acmPort = regexp.MustCompile(`^/dev/ttyACM[0-9]+$`)

func ports() ([]string, error) {
	details, err := enumerator.GetDetailedPortsList()
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, dev := range details {
		if !dev.IsUSB || !acmPort.MatchString(dev.Name) || !strings.EqualFold(dev.VID, "1d6b") ||
			!strings.EqualFold(dev.PID, "0104") || !validHex(dev.SerialNumber, 16) {
			continue
		}
		usbInterface, err := filepath.EvalSymlinks(filepath.Join("/sys/class/tty", filepath.Base(dev.Name), "device"))
		if err != nil {
			continue
		}
		maker, err := os.ReadFile(filepath.Join(filepath.Dir(usbInterface), "manufacturer"))
		if err != nil || strings.TrimSpace(string(maker)) != "RustSimHub" {
			continue
		}
		if info, err := os.Lstat(dev.Name); err == nil && info.Mode()&os.ModeCharDevice != 0 {
			paths = append(paths, dev.Name)
		}
	}
	return paths, nil
}

func openPort(path string) (port, error) {
	return serial.Open(path, &serial.Mode{BaudRate: 115200})
}
