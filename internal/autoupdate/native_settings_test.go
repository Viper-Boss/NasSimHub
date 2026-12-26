package autoupdate

import "testing"

func TestNativeSettingsPersistence(t *testing.T) {
	f := setup(t)
	if f.manager.Status().Settings.InstallHub {
		t.Fatal("implicit opt-in")
	}
	s := Settings{Auto: true, InstallHub: true, Channel: "stable"}
	if err := f.manager.SetSettings(s); err != nil {
		t.Fatal(err)
	}
	f.open(t)
	if f.manager.Status().Settings != s {
		t.Fatal("lost policy")
	}
	s.Channel = "beta"
	if f.manager.SetSettings(s) == nil {
		t.Fatal("beta")
	}
	s.Channel = "stable"
	s.Auto = false
	if f.manager.SetSettings(s) == nil {
		t.Fatal("requires downloads")
	}
}
