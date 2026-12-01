// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// A leftover staging file makes the result uncertain but does not prevent
// established profiles from loading. Pairing requires a fresh manual code.
const pairingStagingFile = ".pairing"

func PairProfile(ctx context.Context, directory string, candidate Candidate, line, code string, replace bool) (Config, error) {
	return pairProfile(ctx, directory, candidate, line, code, replace, InspectCandidate, Pair)
}

func pairProfile(ctx context.Context, directory string, candidate Candidate, line, code string, replace bool,
	inspect func(context.Context, string) (Candidate, error),
	pair func(context.Context, string, string) (Credential, error)) (Config, error) {
	if !filepath.IsAbs(directory) || filepath.Clean(directory) != directory || directory == "/" ||
		!validLine(line) || !validEnrollmentCode(code) {
		return Config{}, ErrInvalid
	}
	mac, err := net.ParseMAC(candidate.MAC)
	if err != nil || len(mac) != 6 || mac.String() != candidate.MAC {
		return Config{}, ErrInvalid
	}
	root, err := unix.Open(directory, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return Config{}, ErrInvalid
	}
	dir := os.NewFile(uintptr(root), "rustsimhub-bt-profiles")
	defer dir.Close()
	var stat unix.Stat_t
	if unix.Fstat(root, &stat) != nil || stat.Mode&0777 != 0700 || stat.Uid != uint32(os.Geteuid()) {
		return Config{}, ErrInvalid
	}
	if err := unix.Flock(root, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return Config{}, ErrEnrollmentBusy
	}
	existing, err := loadPeerProfiles(dir)
	if err != nil {
		return Config{}, err
	}
	var previous *peerProfile
	for i := range existing {
		profile := &existing[i]
		peer, err := net.ParseMAC(profile.config.Peer)
		samePeer := err == nil && peer.String() == candidate.MAC
		sameLine := profile.config.LineID == line
		if !samePeer && !sameLine {
			continue
		}
		if !replace || !samePeer || !sameLine || previous != nil {
			return Config{}, ErrAlreadyPaired
		}
		previous = profile
	}
	if replace && previous == nil || !replace && len(existing) == MaxPeers {
		return Config{}, ErrAlreadyPaired
	}
	current, err := inspect(ctx, candidate.MAC)
	if err != nil || current != candidate {
		return Config{}, ErrCandidateChanged
	}
	// The directory is owned by this service and currently locked.
	if err := unix.Unlinkat(root, pairingStagingFile, 0); err != nil && !errors.Is(err, unix.ENOENT) {
		return Config{}, ErrInvalid
	}
	fd, err := unix.Openat(root, pairingStagingFile, unix.O_WRONLY|unix.O_NOFOLLOW|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC, 0600)
	if err != nil {
		return Config{}, ErrInvalid
	}
	stage := os.NewFile(uintptr(fd), "rustsimhub-bt-enrollment")
	defer stage.Close()
	defer unix.Unlinkat(root, pairingStagingFile, 0)
	pairCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	credential, err := pair(pairCtx, candidate.MAC, code)
	if err != nil {
		return Config{}, err
	}
	config := Config{Peer: candidate.MAC, LineID: line, Credential: credential}
	name := strings.ReplaceAll(candidate.MAC, ":", "") + ".json"
	flags := uint(unix.RENAME_NOREPLACE)
	if previous != nil {
		config.SocketDirectory = previous.config.SocketDirectory
		name = previous.name
		flags = 0
	}
	if json.NewEncoder(stage).Encode(config) != nil || stage.Sync() != nil || stage.Close() != nil ||
		unix.Renameat2(root, pairingStagingFile, root, name, flags) != nil || dir.Sync() != nil {
		return Config{}, ErrUnknown
	}
	return config, nil
}

func validEnrollmentCode(code string) bool {
	if len(code) != 6 {
		return false
	}
	for _, digit := range []byte(code) {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}
