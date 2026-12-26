// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/human-agent65535/modemdeck/internal/devicetls"
	"io"
	"net"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"
)

const NetworkPort = "7602"
const discoveryMarker = "RUSTSIMHUB-NAS/1\n"

type NetworkRoute struct {
	Address     string `json:"address"`
	Certificate string `json:"certificate"`
}

type Paths struct {
	USB       *NetworkRoute `json:"usb,omitempty"`
	WiFi      *NetworkRoute `json:"wifi,omitempty"`
	Bluetooth string        `json:"bluetooth,omitempty"`
}

func (r NetworkRoute) valid() bool {
	ip, err := netip.ParseAddr(r.Address)
	pin, pinErr := hex.DecodeString(r.Certificate)
	return err == nil && ip.Is4() && ip.IsPrivate() && pinErr == nil && len(pin) == sha256.Size
}

func tlsRoute(ctx context.Context, ip string, pin []byte) (*tls.Conn, string, error) {
	return tlsAddress(ctx, net.JoinHostPort(ip, NetworkPort), pin)
}

func tlsAddress(ctx context.Context, address string, pin []byte) (*tls.Conn, string, error) {
	handshake, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	dial := (&net.Dialer{Timeout: 750 * time.Millisecond}).DialContext
	conn, err := devicetls.Dial(handshake, dial, address, pin)
	if errors.Is(err, devicetls.ErrIdentity) {
		return nil, "", ErrDenied
	}
	if err != nil {
		return nil, "", err
	}
	return conn, hex.EncodeToString(pin), nil
}

// Unauthenticated probes return only address and certificate fingerprint.
// A fingerprint discovered on the network is a hint for manual verification.
func probe(ctx context.Context, ip string) (NetworkRoute, error) {
	handshake, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	conn, digest, err := devicetls.Discover(handshake, (&net.Dialer{Timeout: 750 * time.Millisecond}).DialContext, net.JoinHostPort(ip, NetworkPort))
	fingerprint := hex.EncodeToString(digest[:])
	if err != nil {
		return NetworkRoute{}, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(time.Second))
	if _, err = conn.Write([]byte{4}); err != nil {
		return NetworkRoute{}, err
	}
	marker := make([]byte, len(discoveryMarker))
	if _, err = io.ReadFull(conn, marker); err != nil || string(marker) != discoveryMarker {
		return NetworkRoute{}, ErrInvalid
	}
	return NetworkRoute{ip, fingerprint}, nil
}

// Search bounded /24 neighborhoods of private IPv4 interfaces (at most four).
// The USB Ethernet subnet is also included when it is actually configured.
func DiscoverNetwork(ctx context.Context) []NetworkRoute {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	ifaces, _ := net.Interfaces()
	addresses := map[netip.Addr]bool{}
	seen := map[netip.Prefix]bool{}
	var networks []netip.Prefix
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if strings.HasPrefix(iface.Name, "docker") || strings.HasPrefix(iface.Name, "veth") || strings.HasPrefix(iface.Name, "br-") {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			prefix, err := netip.ParsePrefix(a.String())
			if err != nil || !prefix.Addr().Is4() || !prefix.Addr().IsPrivate() {
				continue
			}
			addresses[prefix.Addr()] = true
			bits := max(24, prefix.Bits())
			neighborhood := netip.PrefixFrom(prefix.Addr(), bits).Masked()
			if len(networks) < 4 && !seen[neighborhood] {
				seen[neighborhood] = true
				networks = append(networks, neighborhood)
			}
		}
	}
	jobs := make(chan string)
	result := make(chan NetworkRoute, 64)
	var wg sync.WaitGroup
	for i := 0; i < 48; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ip := range jobs {
				if ctx.Err() != nil {
					return
				}
				route, err := probe(ctx, ip)
				if err == nil {
					select {
					case result <- route:
					case <-ctx.Done():
						return
					}
				}
			}
		}()
	}
	go func() {
		defer close(jobs)
		for _, prefix := range networks {
			ip := prefix.Addr()
			for next := ip.Next(); prefix.Contains(next.Next()); next = next.Next() {
				if addresses[next] {
					continue
				}
				select {
				case jobs <- next.String():
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	go func() { wg.Wait(); close(result) }()
	var found []NetworkRoute
	for route := range result {
		found = append(found, route)
	}
	sort.Slice(found, func(i, j int) bool { return found[i].Address < found[j].Address })
	return found
}

func networkDial(route NetworkRoute) (dialFunc, error) {
	if !route.valid() {
		return nil, ErrInvalid
	}
	pin, _ := hex.DecodeString(route.Certificate)
	return func(ctx context.Context, channel byte) (net.Conn, error) {
		conn, _, err := tlsRoute(ctx, route.Address, pin)
		if err != nil {
			return nil, err
		}
		// Control selector is written by exchange. PCM has its own selector.
		if channel == audioChannel {
			if err = conn.SetDeadline(time.Now().Add(3 * time.Second)); err == nil {
				_, err = conn.Write([]byte{3})
			}
			if err != nil {
				conn.Close()
				return nil, err
			}
			_ = conn.SetDeadline(time.Time{})
		} else if channel != controlChannel {
			conn.Close()
			return nil, ErrInvalid
		}
		return conn, nil
	}, nil
}

func PairNetwork(ctx context.Context, route NetworkRoute, code string) (Credential, error) {
	dial, err := networkDial(route)
	if err != nil {
		return Credential{}, err
	}
	return enroll(ctx, dial, code)
}

type SelectedPaths struct {
	mu         sync.Mutex
	paths      Paths
	credential Credential
	current    string
	verifiedAt time.Time
}

// NewMultipath retains a single call owner, nonce space and PCM session
// across USB Ethernet, Wi-Fi and an already authenticated BlueZ bond.
func NewMultipath(paths Paths, credential Credential) (*Client, *SelectedPaths, error) {
	if credential.Agent == "" || credential.Key == [32]byte{} {
		return nil, nil, ErrInvalid
	}
	if err := validatePaths(paths); err != nil {
		return nil, nil, err
	}
	set := &SelectedPaths{paths: paths, credential: credential}
	return newClient(set.dial, credential), set, nil
}

func validatePaths(paths Paths) error {
	if paths.USB != nil && !paths.USB.valid() || paths.WiFi != nil && !paths.WiFi.valid() {
		return ErrInvalid
	}
	if paths.USB != nil && !strings.HasPrefix(paths.USB.Address, "10.55.0.") {
		return ErrInvalid
	}
	if paths.Bluetooth != "" {
		if _, err := net.ParseMAC(paths.Bluetooth); err != nil {
			return ErrInvalid
		}
	}
	if paths.USB == nil && paths.WiFi == nil && paths.Bluetooth == "" {
		return ErrInvalid
	}
	return nil
}

func (s *SelectedPaths) Current() string { s.mu.Lock(); defer s.mu.Unlock(); return s.current }
func (s *SelectedPaths) SetWiFi(route NetworkRoute) error {
	if !route.valid() {
		return ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paths.WiFi = &route
	s.verifiedAt = time.Time{}
	return nil
}

var errNoRoute = errors.New("no authenticated RustSimHub route")

type routeCandidate struct {
	name string
	dial dialFunc
}

func (s *SelectedPaths) dial(ctx context.Context, channel byte) (net.Conn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var candidates []routeCandidate
	usb := s.paths.USB
	if usb == nil && s.paths.WiFi != nil && hasUSBSubnet() {
		usb = &NetworkRoute{Address: "10.55.0.2", Certificate: s.paths.WiFi.Certificate}
	}
	for _, item := range []struct {
		name  string
		route *NetworkRoute
	}{{"usb", usb}, {"wifi", s.paths.WiFi}} {
		if item.route != nil {
			if dial, err := networkDial(*item.route); err == nil {
				candidates = append(candidates, routeCandidate{item.name, dial})
			}
		}
	}
	if s.paths.Bluetooth != "" {
		if dial, err := hostDial(s.paths.Bluetooth); err == nil {
			candidates = append(candidates, routeCandidate{"bluetooth", dial})
		}
	}
	return s.selectDial(ctx, channel, candidates)
}

func (s *SelectedPaths) selectDial(ctx context.Context, channel byte, candidates []routeCandidate) (net.Conn, error) {
	// Preference is reevaluated at health polls, while each immediate request
	// tries the last authenticated route first for low call-control latency.
	if time.Since(s.verifiedAt) < 5*time.Second {
		sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].name == s.current && candidates[j].name != s.current })
	}
	reason := ""
	for i, c := range candidates {
		if ctx.Err() != nil {
			break
		}
		verified := c.name != s.current || time.Since(s.verifiedAt) >= 5*time.Second
		if verified {
			// Never let an unreachable preferred route consume the whole
			// poll deadline and starve the working fallback.
			budget := 3500 * time.Millisecond
			if i+1 < len(candidates) {
				budget = 900 * time.Millisecond
				if deadline, ok := ctx.Deadline(); ok {
					budget = min(budget, time.Until(deadline)/time.Duration(len(candidates)-i+1))
				}
			}
			verify, cancel := context.WithTimeout(ctx, budget)
			_, err := newClient(c.dial, s.credential).Device(verify)
			cancel()
			if err != nil {
				reason = mergeFailure(reason, err)
				continue
			}
		}
		// Even the most recently verified endpoint can disappear between
		// requests. Leave a dial budget for the remaining candidates.
		attempt := ctx
		cancelDial := func() {}
		if i+1 < len(candidates) {
			left := 1200 * time.Millisecond
			if end, ok := ctx.Deadline(); ok {
				left = min(left, time.Until(end)/time.Duration(len(candidates)-i))
			}
			attempt, cancelDial = context.WithTimeout(ctx, left)
		}
		conn, err := c.dial(attempt, channel)
		cancelDial()
		if err == nil {
			s.current = c.name
			if verified {
				s.verifiedAt = time.Now()
			}
			return conn, nil
		}
		reason = mergeFailure(reason, err)
	}
	s.current = ""
	if reason == "" {
		reason = classifyFailure(ctx.Err())
	}
	return nil, &routeOutage{reason, fmt.Errorf("%w: %w", errNoRoute, errors.Join(ErrDenied, ctx.Err()))}
}

func hasUSBSubnet() bool {
	addrs, _ := net.InterfaceAddrs()
	for _, addr := range addrs {
		prefix, e := netip.ParsePrefix(addr.String())
		if e == nil && prefix.Addr().Is4() && prefix.Contains(netip.MustParseAddr("10.55.0.2")) && strings.HasPrefix(prefix.Addr().String(), "10.55.0.") {
			return true
		}
	}
	return false
}
