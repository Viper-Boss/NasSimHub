// Package rustsimusb binds RustSimHub over its physical USB maintenance port.
// It never dials a network address or exposes the maintenance tty to the API.
package rustsimusb

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

type Device struct {
	DeviceKey  string     `json:"device_key"`
	Generation uint32     `json:"generation"`
	Model      string     `json:"model,omitempty"`
	Bytes      uint64     `json:"bytes,omitempty"`
	State      string     `json:"state"`
	LineStatus string     `json:"line_status,omitempty"`
	Telemetry  *Telemetry `json:"telemetry,omitempty"`
}

type Scan struct {
	Devices     []Device `json:"devices"`
	Unavailable int      `json:"unavailable"`
	Unsupported int      `json:"unsupported"`
}

type Selection struct {
	DeviceKey  string `json:"device_key"`
	Generation uint32 `json:"generation"`
	Replace    bool   `json:"replace"`
}

type memory struct {
	Seed    string            `json:"seed"`
	Devices map[string]Device `json:"devices"`
}

type Service struct {
	mu   sync.Mutex
	path string
	list func() ([]string, error)
	open func(string) (port, error)
}

func New(dataDirectory string) *Service {
	return &Service{path: filepath.Join(dataDirectory, "rustsimhub-usb", "binding.json"), list: ports, open: openPort}
}

func (s *Service) load() (memory, error) {
	info, err := os.Lstat(s.path)
	if errors.Is(err, os.ErrNotExist) {
		var seed [ed25519.SeedSize]byte
		if _, err := rand.Read(seed[:]); err != nil {
			return memory{}, err
		}
		state := memory{Seed: hex.EncodeToString(seed[:]), Devices: make(map[string]Device)}
		return state, s.save(state)
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 || info.Size() > 64<<10 {
		return memory{}, errors.New("invalid RustSimHub USB state file")
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return memory{}, err
	}
	var state memory
	if json.Unmarshal(data, &state) != nil || !validHex(state.Seed, ed25519.SeedSize) || state.Devices == nil {
		return memory{}, errors.New("invalid RustSimHub USB state")
	}
	for id, device := range state.Devices {
		if !validHex(id, ed25519.PublicKeySize) || device.DeviceKey != id || device.Generation == 0 ||
			device.State != "offline" || device.LineStatus != "" || device.Telemetry != nil {
			return memory{}, errors.New("invalid RustSimHub USB device record")
		}
	}
	return state, nil
}

func (s *Service) save(state memory) error {
	directory := filepath.Dir(s.path)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return err
	}
	dir, err := os.Open(directory)
	if err != nil {
		return err
	}
	defer dir.Close()
	info, err := os.Lstat(directory)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		return errors.New("invalid RustSimHub USB state directory")
	}
	file, err := os.CreateTemp(directory, ".binding-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(state)
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(file.Name(), s.path); err != nil {
		return err
	}
	return dir.Sync()
}

type connected struct {
	path string
	info deviceReply
	dev  Device
}

func (s *Service) connected(ctx context.Context, paths []string) ([]connected, Scan) {
	var out []connected
	result := Scan{Devices: []Device{}}
	for _, path := range paths {
		if ctx.Err() != nil {
			break
		}
		device, err := s.probe(ctx, path)
		switch {
		case errors.Is(err, ErrUnsupported):
			result.Unsupported++
		case err != nil:
			result.Unavailable++
		default:
			out = append(out, device)
		}
	}
	counts := make(map[string]int, len(out))
	for _, device := range out {
		counts[device.info.DeviceKey]++
	}
	unique := out[:0]
	for _, device := range out {
		if counts[device.info.DeviceKey] == 1 {
			unique = append(unique, device)
		} else {
			result.Unavailable++
		}
	}
	return unique, result
}

func (s *Service) probe(ctx context.Context, path string) (connected, error) {
	l, err := openLink(s.open, path)
	if err != nil {
		return connected{}, err
	}
	defer l.port.Close()
	info, err := l.info(ctx)
	if err != nil {
		return connected{}, err
	}
	device := Device{DeviceKey: info.DeviceKey, Generation: info.Generation, State: "available"}
	var model details
	if err := l.exchange(ctx, "RSHUSB1 DEVICE_INFO", &model); err == nil && model.OK {
		if model.Board == "UFI003" || model.Board == "UFI001C" {
			device.Model = model.Board
		}
		if model.Sectors < 1<<40 {
			device.Bytes = model.Sectors * 512
		}
	}
	return connected{path: path, info: info, dev: device}, nil
}

func (s *Service) Scan(ctx context.Context) (Scan, error) {
	if !s.mu.TryLock() {
		return Scan{}, ErrBusy
	}
	defer s.mu.Unlock()
	paths, err := s.list()
	if err != nil {
		return Scan{}, err
	}
	state, err := s.load()
	if err != nil {
		return Scan{}, err
	}
	key := ed25519.NewKeyFromSeed(hexBytes(state.Seed))
	nas := hex.EncodeToString(key.Public().(ed25519.PublicKey))
	connected, scan := s.connected(ctx, paths)
	if err := ctx.Err(); err != nil {
		return Scan{}, err
	}
	seen := make(map[string]bool, len(connected))
	changed := false
	for _, connection := range connected {
		device := connection.dev
		seen[device.DeviceKey] = true
		if connection.info.NASKey != nil {
			if *connection.info.NASKey == nas {
				device.State = "unverified"
				if verified, reading, err := s.verify(ctx, connection, key); err == nil {
					device.State, device.LineStatus, device.Telemetry = "bound", verified.Status, reading
					known := device
					known.LineStatus, known.State, known.Telemetry = "", "offline", nil
					if state.Devices[device.DeviceKey] != known {
						state.Devices[device.DeviceKey] = known
						changed = true
					}
				}
			} else {
				device.State = "owned_elsewhere"
			}
		}
		scan.Devices = append(scan.Devices, device)
	}
	for key, device := range state.Devices {
		if !seen[key] {
			scan.Devices = append(scan.Devices, device)
		}
	}
	if changed {
		if err := s.save(state); err != nil {
			return Scan{}, err
		}
	}
	sort.Slice(scan.Devices, func(i, j int) bool { return scan.Devices[i].DeviceKey < scan.Devices[j].DeviceKey })
	return scan, ctx.Err()
}

func (s *Service) verify(ctx context.Context, connection connected, key ed25519.PrivateKey) (deviceReply, *Telemetry, error) {
	l, err := openLink(s.open, connection.path)
	if err != nil {
		return deviceReply{}, nil, err
	}
	defer l.port.Close()
	reply, err := l.authenticateOperation(ctx, connection.info, key, "telemetry", 3)
	if errors.Is(err, ErrUnsupported) {
		reply, err = l.authenticate(ctx, connection.info, key, false)
	}
	if err != nil || reply.Telemetry == "" {
		return reply, nil, err
	}
	reading, err := decodeTelemetry(reply.Telemetry)
	return reply, reading, err
}

func (s *Service) Bind(ctx context.Context, input Selection) (Device, error) {
	if !validHex(input.DeviceKey, ed25519.PublicKeySize) {
		return Device{}, ErrChanged
	}
	if !s.mu.TryLock() {
		return Device{}, ErrBusy
	}
	defer s.mu.Unlock()
	paths, err := s.list()
	if err != nil {
		return Device{}, err
	}
	state, err := s.load()
	if err != nil {
		return Device{}, err
	}
	key := ed25519.NewKeyFromSeed(hexBytes(state.Seed))
	nas := hex.EncodeToString(key.Public().(ed25519.PublicKey))
	connections, _ := s.connected(ctx, paths)
	for _, connection := range connections {
		if connection.info.DeviceKey != input.DeviceKey {
			continue
		}
		l, err := openLink(s.open, connection.path)
		if err != nil {
			return Device{}, err
		}
		defer l.port.Close()
		info, err := l.info(ctx)
		if err != nil {
			return Device{}, err
		}
		if info.DeviceKey != input.DeviceKey || info.Generation != input.Generation ||
			info.NASKey != nil && *info.NASKey != nas && !input.Replace {
			return Device{}, ErrChanged
		}
		if info.NASKey == nil || *info.NASKey != nas {
			info, err = l.authenticate(ctx, info, key, true)
			if err != nil {
				return Device{}, err
			}
		}
		verified, err := l.authenticate(ctx, info, key, false)
		if err != nil {
			return Device{}, err
		}
		device := connection.dev
		device.Generation = verified.Generation
		device.State = "offline"
		state.Devices[device.DeviceKey] = device
		if err := s.save(state); err != nil {
			return Device{}, err
		}
		device.State, device.LineStatus = "bound", verified.Status
		return device, nil
	}
	return Device{}, ErrUnreachable
}
