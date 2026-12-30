// SPDX-License-Identifier: AGPL-3.0-only
package siphub

import (
	"context"
	"encoding/json"
	"github.com/human-agent65535/modemdeck/internal/airsimgw"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func calendarHome() Configuration {
	c := house()
	r := &c.Lines[0]
	r.Sequential = true
	r.Fallback = []string{"203"}
	r.NoAnswer = "mailbox"
	r.Schedule = &RingSchedule{Zone: "Asia/Shanghai", Holidays: []string{"2026-01-01"}, Rules: []RingWindow{
		{Name: "Holiday", Day: "holiday", Start: "00:00", End: "00:00", Mode: "silent"},
		{Name: "Night", Day: "weekday", Start: "22:00", End: "07:00", Mode: "subset", Members: []string{"203"}},
		{Name: "Weekend", Day: "weekend", Start: "00:00", End: "00:00", Mode: "subset", Members: []string{"201", "203"}},
	}}
	return c
}

func TestScheduleAndDraftPreview(t *testing.T) {
	c := calendarHome()
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	r := c.Lines[0]
	for _, tc := range []struct {
		stamp          string
		match, seconds int
		groups         [][]string
	}{
		{"2026-01-01T01:01", 1, 0, [][]string{}},
		{"2026-01-02T06:15", 0, 10, [][]string{{"201"}, {"202"}, {"203"}}},
		{"2026-01-02T22:00", 2, 30, [][]string{{"203"}}},
		{"2026-01-03T06:59", 2, 30, [][]string{{"203"}}},
		{"2026-01-03T07:00", 3, 15, [][]string{{"201"}, {"203"}}},
	} {
		plan, err := PreviewRoute(r, tc.stamp)
		if err != nil || plan.Rule != tc.match || plan.Seconds != tc.seconds || !reflect.DeepEqual(plan.Stages, tc.groups) {
			t.Fatalf("%s: %#v %v", tc.stamp, plan, err)
		}
		if (plan.NoAnswer == "manual") != (tc.match == 1) {
			t.Fatal("unexpected automatic answer", plan)
		}
	}
	if _, err := PreviewRoute(r, "2026-02-30T12:00"); err == nil {
		t.Fatal("invalid preview date")
	}
	if _, err := PreviewRoute(r, "2026-02-15T24:00"); err == nil {
		t.Fatal("invalid preview time")
	}
	d := c.Redacted()
	d.Lines[0].Schedule.Holidays[0] = "2025-01-01"
	d.Lines[0].Schedule.Rules[1].Members[0] = "201"
	if !reflect.DeepEqual(c, calendarHome()) {
		t.Fatal("aliasing modified the active schedule")
	}
}

func TestScheduleChecksAndDND(t *testing.T) {
	for _, edit := range []func(*RingSchedule){
		func(s *RingSchedule) { s.Zone = "Invalid/Zone" },
		func(s *RingSchedule) { s.Holidays = []string{"2026-02-29"} },
		func(s *RingSchedule) { s.Rules[0].End = "24:59" },
		func(s *RingSchedule) { s.Rules[1].Members = []string{"299"} },
		func(s *RingSchedule) { s.Rules[1].Members = nil },
		func(s *RingSchedule) { s.Rules[1].Members = []string{"201", "201"} },
		func(s *RingSchedule) { s.Rules[0].Mode = "forward" },
	} {
		c := calendarHome()
		edit(c.Lines[0].Schedule)
		if c.Validate() == nil {
			t.Fatal("unsafe schedule accepted")
		}
	}
	c := calendarHome()
	c.Lines[0].Schedule.Rules[0].Day = "all"
	g := Gateway{}
	if _, ok := g.ringStagesOutcome(context.Background(), g.identity("line_a"), c.Lines[0], airsimgw.Call{}); ok {
		t.Fatal("silent must not answer")
	}
	m := Manager{config: c}
	result := m.IncomingPlan("line_a")
	if result.Action != "manual" || result.RingTime != 0 || m.IncomingPlan("line_b").RingTime != 30*time.Second {
		t.Fatal(result)
	}
}

func TestLivePhoneStatesAndExactSIMBinding(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ari/endpoints/PJSIP":
			w.Write([]byte(`[{"resource":"201","state":"online","channel_ids":["a"]},{"resource":"202","state":"online","channel_ids":["b"]},{"resource":"203","state":"offline"},{"resource":"240","state":"online"}]`))
		case "/ari/channels":
			w.Write([]byte(`[{"id":"a","state":"Ringing"},{"id":"b","state":"Up"}]`))
		default:
			t.Errorf("unknown request %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	ari, err := newARI(srv.URL+"/ari", "test", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	g := &Gateway{channels: map[string]*phoneLeg{}}
	g.register("a")
	g.trackLine("a", "line_a")
	m := Manager{ari: ari, config: calendarHome(), gateway: g}
	snap := m.Snapshot(t.Context())
	rows := snap.Endpoints
	if len(rows) != 3 || rows[0].Activity != "ringing" || !reflect.DeepEqual(rows[0].Lines, []string{"line_a"}) ||
		rows[1].Activity != "talking" || len(rows[1].Lines) != 0 || rows[2].Activity != "offline" || len(snap.Plans) != 2 {
		t.Fatal(rows)
	}
	g.unregister("a")
	if len(m.Snapshot(t.Context()).Endpoints[0].Lines) != 0 {
		t.Fatal("stale SIM after release")
	}
	if _, err := json.Marshal(snap); err != nil {
		t.Fatal(err)
	}
}
