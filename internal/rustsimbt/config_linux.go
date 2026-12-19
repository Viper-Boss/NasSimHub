// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

func LoadConfig(path string) (Config, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return Config{}, ErrInvalid
	}
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return Config{}, errors.New("RustSimHub Bluetooth: cannot open private configuration")
	}
	return decodeConfig(fd)
}

// LoadPeerConfigs reads only private, directly contained profile files.
func LoadPeerConfigs(path string) ([]Config, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return nil, ErrInvalid
	}
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, errors.New("RustSimHub Bluetooth: cannot open private profile directory")
	}
	dir := os.NewFile(uintptr(fd), "rustsimhub-bt-profiles")
	defer dir.Close()
	var stat unix.Stat_t
	if unix.Fstat(fd, &stat) != nil || stat.Mode&0777 != 0700 || stat.Uid != uint32(os.Geteuid()) {
		return nil, errors.New("RustSimHub Bluetooth: profile directory must be private")
	}
	profiles, err := loadPeerProfiles(dir)
	if err != nil {
		return nil, err
	}
	configs := make([]Config, 0, len(profiles))
	for _, profile := range profiles {
		configs = append(configs, profile.config)
	}
	return configs, nil
}

type peerProfile struct {
	name   string
	config Config
}

func loadPeerProfiles(dir *os.File) ([]peerProfile, error) {
	fd := int(dir.Fd())
	names, err := dir.Readdirnames(MaxPeers + 3)
	if (err != nil && !errors.Is(err, io.EOF)) || len(names) > MaxPeers+2 {
		return nil, ErrInvalid
	}
	profiles := make([]peerProfile, 0, len(names))
	for _, name := range names {
		if name == pairingStagingFile || name == ".disabled" {
			continue
		}
		if !strings.HasSuffix(name, ".json") || strings.HasPrefix(name, ".") {
			return nil, ErrInvalid
		}
		profile, err := unix.Openat(fd, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
		if err != nil {
			return nil, errors.New("RustSimHub Bluetooth: cannot open a private profile")
		}
		config, err := decodeConfig(profile)
		if err != nil {
			return nil, err
		}
		profiles = append(profiles, peerProfile{name: name, config: config})
	}
	if len(profiles) > MaxPeers {
		return nil, ErrInvalid
	}
	return profiles, nil
}

func decodeConfig(fd int) (Config, error) {
	file := os.NewFile(uintptr(fd), "rustsimhub-bt-config")
	defer file.Close()
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil || stat.Mode&unix.S_IFMT != unix.S_IFREG ||
		stat.Mode&0777 != 0600 || stat.Uid != uint32(os.Geteuid()) || stat.Nlink != 1 || stat.Size > 4096 {
		return Config{}, errors.New("RustSimHub Bluetooth: configuration must be a private regular file")
	}
	raw, err := io.ReadAll(io.LimitReader(file, 4097))
	if err != nil || len(raw) > 4096 {
		return Config{}, ErrInvalid
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var config Config
	if decoder.Decode(&config) != nil || decoder.Decode(new(any)) != io.EOF || !validLine(config.LineID) {
		return Config{}, ErrInvalid
	}
	return config, nil
}
