package httpapi

import (
	"github.com/human-agent65535/modemdeck/internal/rustsimbt"
	"github.com/human-agent65535/modemdeck/internal/rustsimlan"
	"path/filepath"
	"testing"
	"time"
)

func TestPilotGuards(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	if readPilot(path).State != "off" {
		t.Fatal("not opt-in")
	}
	p := stickPilot{State: "installing", ID: "pilot", Epoch: 12}
	if savePilot(path, p) != nil || readPilot(path) != p {
		t.Fatal("missing restart guard")
	}
	d := rustsimbt.DeviceView{Online: true, UpdateAuthorized: true, Registered: true, Seen: time.Now()}
	if !pilotHealthy(d) {
		t.Fatal("healthy")
	}
	d.InCall = true
	if pilotHealthy(d) {
		t.Fatal("call")
	}
	d.InCall = false
	d.Diagnostics.Alerts = []string{"space"}
	if pilotHealthy(d) {
		t.Fatal("space")
	}
	a := rustsimlan.UpdateReceipt{Request: "a", Manifest: "m", Epoch: 12}
	b := a
	b.Request = "b"
	if sameReceipt(a, b) {
		t.Fatal("unrelated receipt")
	}
}
