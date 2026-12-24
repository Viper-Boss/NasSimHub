package rustsimbt

import (
	"bytes"
	"strings"
	"testing"
)

func TestUpdateIdentityIsPairAndPinSpecific(t *testing.T) {
	c := Credential{Agent: "agent", Key: [32]byte{1}}
	a, e := pairedUpdateKey(c, strings.Repeat("a", 64))
	if e != nil {
		t.Fatal(e)
	}
	b, _ := pairedUpdateKey(c, strings.Repeat("b", 64))
	c.Key[1] = 2
	d, _ := pairedUpdateKey(c, strings.Repeat("a", 64))
	if bytes.Equal(a, b) || bytes.Equal(a, d) {
		t.Fatal("key reused")
	}
}
