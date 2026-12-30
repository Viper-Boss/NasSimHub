// SPDX-License-Identifier: AGPL-3.0-only
package siphub

import (
	"fmt"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // also used by standalone SIP tools and minimal NAS images
)

// Windows are ordered, anchored to their starting date and half-open.
// Equal start and end denote the entire calendar day.
type RingSchedule struct {
	Zone     string       `json:"zone"`
	Holidays []string     `json:"holidays,omitempty"`
	Rules    []RingWindow `json:"rules"`
}
type RingWindow struct {
	Name    string   `json:"name"`
	Day     string   `json:"day"`
	Start   string   `json:"start"`
	End     string   `json:"end"`
	Mode    string   `json:"mode"`
	Members []string `json:"members,omitempty"`
}

func (s *RingSchedule) clone() *RingSchedule {
	if s == nil {
		return nil
	}
	c := *s
	c.Holidays = slices.Clone(s.Holidays)
	c.Rules = slices.Clone(s.Rules)
	for i := range c.Rules {
		c.Rules[i].Members = slices.Clone(c.Rules[i].Members)
	}
	return &c
}
func validClock(t string) bool { _, err := time.Parse("15:04", t); return len(t) == 5 && err == nil }
func (r LineRoute) validateSchedule() error {
	s := r.Schedule
	if s == nil {
		return nil
	}
	bad := func(field string) error { return fmt.Errorf("%w: ringing schedule %s", ErrInvalidConfig, field) }
	if len(r.Ring) == 0 || len(s.Rules) == 0 || len(s.Rules) > 16 || len(s.Holidays) > 128 {
		return bad("size")
	}
	if len(s.Zone) == 0 || len(s.Zone) > 64 || s.Zone == "Local" {
		return bad("time zone")
	}
	if _, err := time.LoadLocation(s.Zone); err != nil {
		return bad("time zone")
	}
	seen := map[string]bool{}
	for _, day := range s.Holidays {
		if _, err := time.Parse(time.DateOnly, day); err != nil || seen[day] {
			return bad("holiday")
		}
		seen[day] = true
	}
	for _, rule := range s.Rules {
		if len(rule.Name) > 96 || strings.ContainsAny(rule.Name, "\r\n\x00") || strings.TrimSpace(rule.Name) == "" || !validClock(rule.Start) || !validClock(rule.End) {
			return bad("name or hours")
		}
		switch rule.Day {
		case "all", "weekday", "weekend":
		case "holiday":
			if len(s.Holidays) == 0 {
				return bad("holiday list required")
			}
		default:
			return bad("day")
		}
		switch rule.Mode {
		case "silent", "normal":
			if len(rule.Members) > 0 {
				return bad("unexpected members")
			}
		case "subset":
			if len(rule.Members) == 0 {
				return bad("empty members")
			}
			members := map[string]bool{}
			for _, n := range rule.Members {
				if members[n] || (!slices.Contains(r.Ring, n) && !slices.Contains(r.Fallback, n)) {
					return bad("members outside route")
				}
				members[n] = true
			}
		default:
			return bad("mode")
		}
	}
	return nil
}
func (s *RingSchedule) matches(w RingWindow, at time.Time) bool {
	hm := at.Format("15:04")
	if w.Start < w.End {
		if hm < w.Start || hm >= w.End {
			return false
		}
	} else if w.Start > w.End {
		if hm < w.Start && hm >= w.End {
			return false
		}
		if hm < w.End {
			at = at.AddDate(0, 0, -1)
		}
	}
	holiday := slices.Contains(s.Holidays, at.Format(time.DateOnly))
	weekend := at.Weekday() == time.Saturday || at.Weekday() == time.Sunday
	switch w.Day {
	case "holiday":
		return holiday
	case "weekday":
		return !weekend && !holiday
	case "weekend":
		return weekend && !holiday
	default:
		return w.Day == "all"
	}
}

// A schedule can narrow a SIM's ringing list, never add another recipient.
// It cannot grant any outbound or transfer permission.
func (r LineRoute) effective(now time.Time) (LineRoute, int) {
	if r.Schedule == nil {
		return r, 0
	}
	zone, err := time.LoadLocation(r.Schedule.Zone)
	if err != nil {
		r.Ring = nil
		r.Fallback = nil
		r.NoAnswer = "manual"
		return r, 0
	}
	for i, w := range r.Schedule.Rules {
		if !r.Schedule.matches(w, now.In(zone)) {
			continue
		}
		switch w.Mode {
		case "silent":
			r.Ring = nil
			r.Fallback = nil
			r.NoAnswer = "manual"
		case "subset":
			remove := func(n string) bool { return !slices.Contains(w.Members, n) }
			r.Ring = slices.DeleteFunc(slices.Clone(r.Ring), remove)
			r.Fallback = slices.DeleteFunc(slices.Clone(r.Fallback), remove)
			if len(r.Ring) == 0 {
				r.Ring, r.Fallback, r.Sequential = r.Fallback, nil, false
			}
		}
		return r, i + 1
	}
	return r, 0
}

type RingPreview struct {
	LineID   string     `json:"line_id"`
	Local    string     `json:"local"`
	Zone     string     `json:"zone"`
	Rule     int        `json:"rule"`
	Stages   [][]string `json:"stages"`
	Seconds  int        `json:"seconds"`
	NoAnswer string     `json:"no_answer"`
}

func (r LineRoute) preview(now time.Time) RingPreview {
	zone := time.UTC
	if r.Schedule != nil {
		if loc, e := time.LoadLocation(r.Schedule.Zone); e == nil {
			zone = loc
		}
	}
	applied, rule := r.effective(now)
	groups, interval := applied.stages()
	if groups == nil {
		groups = [][]string{}
	}
	return RingPreview{LineID: r.LineID, Local: now.In(zone).Format("2006-01-02 15:04"), Zone: zone.String(), Rule: rule, Stages: groups, Seconds: int(interval / time.Second), NoAnswer: applied.NoAnswer}
}

// PreviewRoute validates an unsaved draft without reading credentials or
// creating a generation. "when" is wall time in the configured SIM zone.
func PreviewRoute(r LineRoute, when string) (RingPreview, error) {
	var empty RingPreview
	if !simLineID.MatchString(r.LineID) || len(r.Ring) == 0 || len(r.Ring)+len(r.Fallback) > 64 ||
		(r.RingSeconds != 0 && (r.RingSeconds < 4 || r.RingSeconds > 30)) ||
		(r.NoAnswer != "" && r.NoAnswer != "manual" && r.NoAnswer != "mailbox") {
		return empty, ErrInvalidConfig
	}
	seen := map[string]bool{}
	for _, n := range slices.Concat(r.Ring, r.Fallback) {
		if seen[n] || !extensionNumber.MatchString(n) {
			return empty, ErrInvalidConfig
		}
		seen[n] = true
	}
	if err := r.validateSchedule(); err != nil {
		return empty, err
	}
	now := time.Now()
	if when != "" {
		zone := time.UTC
		if r.Schedule != nil {
			zone, _ = time.LoadLocation(r.Schedule.Zone)
		}
		const layout = "2006-01-02T15:04"
		t, e := time.ParseInLocation(layout, when, zone)
		if e != nil || t.Format(layout) != when {
			return empty, ErrInvalidConfig
		}
		now = t
	}
	return r.preview(now), nil
}
