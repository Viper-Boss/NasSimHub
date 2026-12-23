package siphub

import (
	"errors"
	"strings"
	"testing"
)

func house() Configuration {
	return Configuration{
		Enabled:         true,
		AdministratorID: "owner-id",
		ListenIP:        "192.168.1.100", Port: 5060, PhoneNetwork: "192.168.1.0/24",
		Lines: []LineRoute{
			{LineID: "line_a", Selector: 1, Ring: []string{"201", "202"}},
			{LineID: "line_b", Selector: 2, Ring: []string{"203"}},
		},
		Extensions: []Extension{
			{Number: "201", Name: "Living room", Password: strings.Repeat("a", 24), AllowedLines: []string{"line_a"}, DefaultLine: "line_a"},
			{Number: "202", Name: "Study", Password: strings.Repeat("b", 24), AllowedLines: []string{"line_a", "line_b"}, DefaultLine: "line_b"},
			{Number: "203", Name: "Bedroom", Password: strings.Repeat("c", 24)},
		},
	}
}

func TestRouting(t *testing.T) {
	c := house()
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct{ ext, dialed, line, number string }{
		{"201", "910086", "line_a", "10086"},
		{"202", "910086", "line_b", "10086"},
		{"202", "*1*+8610086", "line_a", "+8610086"},
		{"202", "*2*10086", "line_b", "10086"},
	} {
		line, number, err := c.ResolveOutbound(row.ext, row.dialed)
		if err != nil || line != row.line || number != row.number {
			t.Fatalf("%+v: %q %q %v", row, line, number, err)
		}
	}
	for _, row := range []struct{ ext, dialed string }{
		{"201", "*2*10086"}, {"203", "910086"}, {"202", "*3*10086"},
		{"202", "*01*10086"}, {"202", "*1*10086;Hangup"}, {"202", "201"},
	} {
		if _, _, err := c.ResolveOutbound(row.ext, row.dialed); !errors.Is(err, ErrForbidden) {
			t.Fatalf("forbidden route %+v returned %v", row, err)
		}
	}
	if group := c.RingGroup("line_a"); len(group) != 2 || group[0] != "201" || group[1] != "202" {
		t.Fatal(group)
	}
	if group := c.RingGroup("line_b"); len(group) != 1 || group[0] != "203" {
		t.Fatal(group)
	}
	c.Enabled = false
	if len(c.RingGroup("line_a")) != 0 {
		t.Fatal("disabled PBX rings")
	}
}

func TestRender(t *testing.T) {
	c := house()
	pjsip, plan, err := RenderAsterisk(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"bind=192.168.1.100:5060", "context=nsh-201", "permit=192.168.1.0/24", "allow=alaw,ulaw", "username=203", "direct_media=no", "supported_algorithms_uas=SHA-256,MD5"} {
		if !strings.Contains(pjsip, value) {
			t.Fatalf("missing %q", value)
		}
	}
	for _, context := range []string{"[nsh-201]", "[nsh-202]", "[nsh-203]"} {
		if !strings.Contains(plan, context) {
			t.Fatal("missing", context)
		}
	}
	if !strings.Contains(plan, "exten => 203,1,Dial(PJSIP/203,35)") || !strings.Contains(plan, "Stasis(nassimhub,out,202,${EXTEN})") {
		t.Fatal("internal and external routes absent")
	}
	if strings.Contains(strings.Split(plan, "[nsh-203]")[1], "Stasis(") {
		t.Fatal("internal-only extension has an external dialplan")
	}
	redacted := c.Redacted()
	if redacted.Extensions[0].Password != "" || c.Extensions[0].Password == "" {
		t.Fatal("redaction mutated configuration or disclosed credentials")
	}
	c.Extensions[0].Password += "\ninclude=public"
	if _, _, err := RenderAsterisk(c); err == nil {
		t.Fatal("config injection accepted")
	}
}

func TestValidation(t *testing.T) {
	for _, mutate := range []func(*Configuration){
		func(c *Configuration) { c.ListenIP = "0.0.0.0" },
		func(c *Configuration) { c.PhoneNetwork = "0.0.0.0/0" },
		func(c *Configuration) { c.Lines[1].Selector = 1 },
		func(c *Configuration) { c.Extensions[1].Number = "201" },
		func(c *Configuration) { c.Extensions[1].Password = c.Extensions[0].Password },
		func(c *Configuration) { c.Extensions[0].DefaultLine = "line_b" },
		func(c *Configuration) { c.Lines[0].Ring = []string{"999"} },
	} {
		c := house()
		mutate(&c)
		if err := c.Validate(); err == nil {
			t.Fatal("invalid config accepted")
		}
	}
}
