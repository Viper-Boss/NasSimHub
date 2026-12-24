package httpapi

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLegacyUnattendedInstallRetired(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	if readPilot(path).State != "off" {
		t.Fatal("not opt-in")
	}
	p := stickPilot{State: "installing", ID: "pilot", Epoch: 12}
	if savePilot(path, p) != nil || readPilot(path) != p {
		t.Fatal("missing restart guard")
	}
	api := &API{}
	api.hub.dir = filepath.Dir(path)
	if err := os.MkdirAll(filepath.Dir(api.pilotPath()), 0700); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"armed", "installing", "stopped"} {
		if savePilot(api.pilotPath(), stickPilot{State: state, ID: "test"}) != nil {
			t.Fatal("fixture")
		}
		api.retirePilot()
		if readPilot(api.pilotPath()) != (stickPilot{State: "off"}) {
			t.Fatal("did not retire legacy setting")
		}
	}
}
