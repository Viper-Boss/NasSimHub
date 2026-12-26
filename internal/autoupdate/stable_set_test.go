package autoupdate

import "testing"

func TestStableFleetRequiresCompleteMatchingPair(t *testing.T) {
	first := release{Kind: Boards[0], Tag: "release", Epoch: 42, Asset: true, SHA256: make([]byte, 32)}
	other := first
	other.Kind = Boards[1]
	if s, e := selectStableSet([]release{first, other}, 41); e != nil || s.Epoch != 42 {
		t.Fatal(e)
	}
	if s, e := selectStableSet([]release{first, other}, 42); e != nil || s.Epoch != 0 {
		t.Fatal("not newer")
	}
	for _, reason := range []string{"different", "beta", "partial", "digest", "duplicate"} {
		b := other
		switch reason {
		case "different":
			b.Tag = "another"
		case "beta":
			b.Preview = true
		case "partial":
			b.Epoch--
		case "digest":
			b.SHA256 = nil
		case "duplicate":
			b.Kind = first.Kind
		}
		if _, e := selectStableSet([]release{first, b}, 41); e == nil {
			t.Fatal(reason)
		}
	}
}
