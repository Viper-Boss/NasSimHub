package rustsimbt

import (
	"testing"
	"time"
)

func TestLiveIMSAndSpeech(t *testing.T) {
	age := uint64(10)
	s := IMSSample{Epoch: 4, Age: &age, Result: "no_imsa", Roaming: true}
	now := time.Now()
	if s.check(3, now) != nil || s.check(4, now).Result != "no_imsa" {
		t.Fatal("wrong epoch")
	}
	age = 361
	if s.check(4, now) != nil {
		t.Fatal("stale")
	}
	age = 5
	s.Result = "invalid"
	if s.check(4, now) != nil {
		t.Fatal("invalid")
	}
	c := Call{ID: "active", Started: now.Format(time.RFC3339Nano), State: "active", Speech: &SpeechSample{At: now.UnixMilli(), Bearer: "volte", Codec: "AMR-WB"}}
	if b, k := c.evidence(); b != "volte" || k != "AMR-WB" {
		t.Fatal("missing codec")
	}
	c.Speech.At--
	if b, k := c.evidence(); b != "" || k != "" {
		t.Fatal("earlier call")
	}
}
