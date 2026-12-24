package rustsimlan

import (
	"bytes"
	"context"
	"testing"
)

func TestUpgradeRequiresPinnedDeviceAndSignedFileFormat(t *testing.T) {
	for _, p := range [][]byte{nil, []byte("RSHAPP01"), make([]byte, 100), append([]byte("RSHAPP01"), make([]byte, 100)...)} {
		if _, e := new(UploadSession).Send(context.Background(), UploadBinding{Caller: "caller", Line: 1, Installed: 1}, Target{}, "", "", nil, p, "", nil); e != ErrInvalid {
			t.Fatal(e)
		}
	}
	a, _ := OwnerKey(make([]byte, 32), " Admin ", "demoPassword!")
	b, _ := OwnerKey(make([]byte, 32), "admin", "demoPassword!")
	if len(a) != 64 || !bytes.Equal(a, b) {
		t.Fatal("login normalization")
	}
}

func TestPinnedUpdateAuthority(t *testing.T) {
	c := client{authority: "10.0.0.1:8443", target: Target{Origin: "https://10.0.0.1:8443"}}
	c.updateAuthority([]string{"rustsimhub-x.local:80", "rustsimhub-x.local.other", "rustsimhub-x.local/path"})
	if c.authority != "10.0.0.1:8443" {
		t.Fatal("invalid host accepted")
	}
	c.updateAuthority([]string{"rustsimhub-0123.local"})
	if c.authority != "rustsimhub-0123.local:8443" || c.target.Origin != "https://10.0.0.1:8443" {
		t.Fatal("changed dial address")
	}
}
