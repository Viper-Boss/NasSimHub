package siphub

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestRingStagesAndPermissions(t *testing.T) {
	c := house()
	r := &c.Lines[0]
	groups, interval := r.stages()
	if !reflect.DeepEqual(groups, [][]string{{"201", "202"}}) || interval != 30*time.Second || r.canTransfer("201", "202") {
		t.Fatal("legacy defaults")
	}
	r.Sequential = true
	r.AllowTransfer = true
	r.Fallback = []string{"203"}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	groups, interval = r.stages()
	if !reflect.DeepEqual(groups, [][]string{{"201"}, {"202"}, {"203"}}) || interval != 10*time.Second {
		t.Fatal(groups, interval)
	}
	detached := c.Redacted()
	detached.Lines[0].Fallback[0] = "201"
	if !r.canTransfer("201", "203") || !r.canTransfer("201", "202") {
		t.Fatal("primary or backup unavailable")
	}
	for _, to := range []string{"201", "204", "910086", "*1*10010", "PJSIP/202", "202\n"} {
		if r.canTransfer("201", to) {
			t.Fatal("unauthorized destination", to)
		}
	}
	for _, f := range []func(*LineRoute){
		func(r *LineRoute) { r.Fallback = []string{"202"} },
		func(r *LineRoute) { r.Fallback = []string{"999"} },
		func(r *LineRoute) { r.RingSeconds = 31 },
		func(r *LineRoute) { r.RingSeconds = 3 },
		func(r *LineRoute) { r.Ring = nil },
	} {
		bad := c.clone()
		f(&bad.Lines[0])
		if bad.Validate() == nil {
			t.Fatal("invalid policy accepted", bad.Lines[0])
		}
	}
	pjsip, _, err := RenderAsterisk(c)
	if err != nil || strings.Count(pjsip, "allow_transfer=no") != len(c.Extensions) {
		t.Fatal("native REFER not disabled")
	}
}

func TestTransferDigitsDoNotReachSIM(t *testing.T) {
	for _, tc := range []struct{ input, pass, target string }{
		{"*1#", "*1#", ""}, {"1**202#", "1", "202"}, {"**2034#", "", "2034"}, {"**910086#", "", "910086"}, {"**20111#", "", ""}, {"**2#", "", ""}, {"**2*3#", "", ""},
		{"**000012#", "", "000012"}, {"**1234567#", "", ""}, {"**123456789#", "", ""}, {"**123A56#", "", ""},
	} {
		var d featureDigits
		var pass, target string
		for _, digit := range tc.input {
			a, b := d.input(string(digit))
			pass += a
			target += b
		}
		if pass != tc.pass || target != tc.target {
			t.Fatal(tc, pass, target)
		}
	}
}

func TestTransferRestoresOriginalLegWhenNewChannelFails(t *testing.T) {
	calls := make(chan string, 6)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ch := r.URL.Query().Get("channel")
		calls <- r.URL.Path + ":" + ch
		if ch == "new" && strings.HasSuffix(r.URL.Path, "addChannel") {
			w.WriteHeader(409)
			return
		}
		w.WriteHeader(204)
	}))
	defer srv.Close()
	ari, err := newARI(srv.URL+"/ari", "test", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	g := Gateway{ari: ari}
	moved, err := g.replacePhone(context.Background(), "bridge", "old", "new")
	if moved || err != nil {
		t.Fatal(moved, err)
	}
	close(calls)
	var got []string
	for call := range calls {
		got = append(got, strings.TrimPrefix(call, "/ari/bridges/bridge/"))
	}
	if !reflect.DeepEqual(got, []string{"removeChannel:old", "addChannel:new", "removeChannel:new", "addChannel:old"}) {
		t.Fatal(got)
	}
}
