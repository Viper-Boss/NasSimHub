package siphub

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const Application = "nassimhub"

var (
	ErrInvalidConfig    = errors.New("invalid SIP configuration")
	ErrForbidden        = errors.New("SIP outbound route not allowed")
	ErrUnknownExtension = errors.New("unknown extension")
	extensionNumber     = regexp.MustCompile("^[1-8][0-9]{2,3}$")
	simLineID           = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")
	securePassword      = regexp.MustCompile("^[a-zA-Z0-9_-]{20,128}$")
	dialNumber          = regexp.MustCompile("^\\+?[0-9]{3,20}$")
)

// Configuration represents a private household PBX. AdministratorID binds
// cellular access to an existing NasSimHub user; the user must still have
// permission to access a line at the instant a command is executed.
type ExtensionGroup struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Members []string `json:"members"`
}
type Configuration struct {
	Groups          []ExtensionGroup `json:"groups,omitempty"`
	Enabled         bool             `json:"enabled"`
	AdministratorID string           `json:"administrator_id"`
	ListenIP        string           `json:"listen_ip"`
	Port            int              `json:"port"`
	PhoneNetwork    string           `json:"phone_network"`
	Extensions      []Extension      `json:"extensions"`
	Lines           []LineRoute      `json:"lines"`
}

type Extension struct {
	Number       string   `json:"number"`
	Name         string   `json:"name"`
	Password     string   `json:"password,omitempty"`
	AllowedLines []string `json:"allowed_lines"`
	DefaultLine  string   `json:"default_line"`
}

type LineRoute struct {
	Schedule      *RingSchedule `json:"schedule,omitempty"`
	GroupID       string        `json:"group_id,omitempty"`
	NoAnswer      string        `json:"no_answer,omitempty"`
	LineID        string        `json:"line_id"`
	Selector      int           `json:"selector"`
	Ring          []string      `json:"ring"`
	Sequential    bool          `json:"sequential,omitempty"`
	RingSeconds   int           `json:"ring_seconds,omitempty"`
	Fallback      []string      `json:"fallback,omitempty"`
	AllowTransfer bool          `json:"allow_transfer,omitempty"`
}

func (c Configuration) Validate() error {
	bad := func(field string) error { return fmt.Errorf("%w: %s", ErrInvalidConfig, field) }
	ip, err := netip.ParseAddr(c.ListenIP)
	if err != nil || !ip.Is4() || !(ip.IsPrivate() || ip.IsLoopback()) {
		return bad("private IPv4 listen address required")
	}
	network, err := netip.ParsePrefix(c.PhoneNetwork)
	if err != nil || !network.Addr().Is4() || network != network.Masked() ||
		!(network.Addr().IsPrivate() || network.Addr().IsLoopback()) || network.Bits() < 8 {
		return bad("private IPv4 phone network required")
	}
	// A prefix must fit within one of the RFC1918 or loopback blocks.
	private := []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "127.0.0.0/8"}
	if !slices.ContainsFunc(private, func(value string) bool {
		block := netip.MustParsePrefix(value)
		return block.Contains(network.Addr()) && block.Bits() <= network.Bits()
	}) {
		return bad("phone network extends outside private addresses")
	}
	if c.Port < 1024 || c.Port > 65535 || len(c.Extensions) > 64 || len(c.Lines) > 32 {
		return bad("port or object count")
	}
	if len(c.Lines) > 0 && !simLineID.MatchString(c.AdministratorID) {
		return bad("administrator id")
	}
	lines := make(map[string]bool, len(c.Lines))
	selectors := make(map[int]bool, len(c.Lines))
	for _, route := range c.Lines {
		if !simLineID.MatchString(route.LineID) || lines[route.LineID] ||
			route.Selector < 1 || route.Selector > 99 || selectors[route.Selector] {
			return bad("duplicate or invalid SIM route")
		}
		lines[route.LineID] = true
		selectors[route.Selector] = true
	}
	extensions := make(map[string]bool, len(c.Extensions))
	passwords := make(map[string]bool, len(c.Extensions))
	for _, phone := range c.Extensions {
		if !extensionNumber.MatchString(phone.Number) || extensions[phone.Number] {
			return bad("duplicate or invalid extension")
		}
		if !securePassword.MatchString(phone.Password) || passwords[phone.Password] {
			return bad("each extension requires a unique random password")
		}
		extensions[phone.Number] = true
		passwords[phone.Password] = true
		if len(phone.Name) > 128 || strings.ContainsAny(phone.Name, "\r\n\x00") {
			return bad("extension name")
		}
		allowed := make(map[string]bool, len(phone.AllowedLines))
		for _, line := range phone.AllowedLines {
			if !lines[line] || allowed[line] {
				return bad("extension line permissions")
			}
			allowed[line] = true
		}
		if phone.DefaultLine != "" && !allowed[phone.DefaultLine] {
			return bad("default line must be allowed")
		}
	}
	if len(c.Groups) > 32 {
		return bad("too many extension groups")
	}
	groups := map[string][]string{}
	for _, group := range c.Groups {
		if !simLineID.MatchString(group.ID) || groups[group.ID] != nil || len(group.Members) == 0 || len(group.Name) > 128 || strings.TrimSpace(group.Name) == "" || strings.ContainsAny(group.Name, "\r\n\x00") {
			return bad("invalid extension group")
		}
		seen := map[string]bool{}
		for _, n := range group.Members {
			if !extensions[n] || seen[n] {
				return bad("invalid extension member")
			}
			seen[n] = true
		}
		groups[group.ID] = group.Members
	}
	for _, route := range c.Lines {
		if route.GroupID != "" && (groups[route.GroupID] == nil || !slices.Equal(groups[route.GroupID], route.Ring)) {
			return bad("group has changed")
		}
		if (route.NoAnswer != "" && route.NoAnswer != "manual" && route.NoAnswer != "mailbox") || (len(route.Ring) == 0 && route.NoAnswer != "") {
			return bad("invalid unanswered action")
		}
		seen := make(map[string]bool, len(route.Ring))
		if (route.RingSeconds != 0 && (route.RingSeconds < 4 || route.RingSeconds > 30)) ||
			(len(route.Ring) == 0 && (len(route.Fallback) != 0 || route.AllowTransfer)) {
			return bad("invalid ringing policy")
		}
		for _, extension := range slices.Concat(route.Ring, route.Fallback) {
			if !extensions[extension] || seen[extension] {
				return bad("invalid ring group")
			}
			seen[extension] = true
		}
		if err := route.validateSchedule(); err != nil {
			return err
		}
	}
	return nil
}

func (c Configuration) Extension(number string) (Extension, bool) {
	for _, phone := range c.Extensions {
		if phone.Number == number {
			return phone, true
		}
	}
	return Extension{}, false
}

// ResolveOutbound chooses the SIM for one authenticated extension.
// 9<number> uses its default SIM; *<selector>*<number> chooses an allowed SIM.
// There is no fallback if that SIM is unavailable.
func (c Configuration) ResolveOutbound(extension, dialed string) (lineID, number string, err error) {
	phone, ok := c.Extension(extension)
	if !c.Enabled || !ok {
		return "", "", ErrUnknownExtension
	}
	switch {
	case strings.HasPrefix(dialed, "9"):
		lineID, number = phone.DefaultLine, dialed[1:]
	case strings.HasPrefix(dialed, "*"):
		selector, destination, found := strings.Cut(dialed[1:], "*")
		slot, parseErr := strconv.Atoi(selector)
		if !found || parseErr != nil || strconv.Itoa(slot) != selector {
			return "", "", ErrForbidden
		}
		number = destination
		for _, route := range c.Lines {
			if route.Selector == slot {
				lineID = route.LineID
				break
			}
		}
	default:
		return "", "", ErrForbidden
	}
	if lineID == "" || !slices.Contains(phone.AllowedLines, lineID) || !dialNumber.MatchString(number) {
		return "", "", ErrForbidden
	}
	return lineID, number, nil
}

func (c Configuration) RingGroup(lineID string) []string {
	if c.Enabled {
		for _, route := range c.Lines {
			if route.LineID == lineID {
				return slices.Clone(route.Ring)
			}
		}
	}
	return nil
}

func (c Configuration) clone() Configuration {
	c.Groups = slices.Clone(c.Groups)
	for i := range c.Groups {
		c.Groups[i].Members = slices.Clone(c.Groups[i].Members)
	}
	c.Extensions = slices.Clone(c.Extensions)
	c.Lines = slices.Clone(c.Lines)
	for i := range c.Extensions {
		c.Extensions[i].AllowedLines = slices.Clone(c.Extensions[i].AllowedLines)
	}
	for i := range c.Lines {
		c.Lines[i].Schedule = c.Lines[i].Schedule.clone()
		c.Lines[i].Ring = slices.Clone(c.Lines[i].Ring)
		c.Lines[i].Fallback = slices.Clone(c.Lines[i].Fallback)
	}
	return c
}

// Redacted returns a detached copy suitable for administrator API responses.
// Existing SIP credentials are never echoed back to web clients.
func (c Configuration) Redacted() Configuration {
	c = c.clone()
	for i := range c.Extensions {
		c.Extensions[i].Password = ""
	}
	return c
}
