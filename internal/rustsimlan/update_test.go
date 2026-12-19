package rustsimlan

import (
	"bytes"
	"context"
	"testing"
)

func TestUpgradeRequiresPinnedDeviceAndSignedFileFormat(t *testing.T) {
	for _, p := range [][]byte{nil, []byte("RSHAPP01"), make([]byte, 100), append([]byte("RSHAPP01"), make([]byte, 100)...)} {
		if _, e := SignedUpdate(context.Background(), Target{}, "", "", p, ""); e != ErrInvalid {
			t.Fatal(e)
		}
	}
	a, _ := OwnerKey(make([]byte, 32), " Admin ", "demoPassword!")
	b, _ := OwnerKey(make([]byte, 32), "admin", "demoPassword!")
	if len(a) != 64 || !bytes.Equal(a, b) {
		t.Fatal("login normalization")
	}
}
