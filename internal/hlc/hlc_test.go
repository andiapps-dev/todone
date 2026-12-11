package hlc

import (
	"testing"
	"time"
)

func TestNowIsStrictlyIncreasingEvenWithFrozenClock(t *testing.T) {
	c, _ := New("phone1")
	frozen := time.UnixMilli(1_800_000_000_000)
	c.now = func() time.Time { return frozen }
	prev := c.Now()
	for i := 0; i < 1000; i++ {
		next := c.Now()
		if Compare(next, prev) <= 0 {
			t.Fatalf("not increasing: %s then %s", prev, next)
		}
		prev = next
	}
}

func TestNowSurvivesClockGoingBackwards(t *testing.T) {
	c, _ := New("phone1")
	t0 := time.UnixMilli(1_800_000_000_000)
	c.now = func() time.Time { return t0 }
	a := c.Now()
	c.now = func() time.Time { return t0.Add(-time.Hour) }
	if b := c.Now(); Compare(b, a) <= 0 {
		t.Fatalf("clock regression produced %s after %s", b, a)
	}
}

func TestObserveMakesLaterEditsWin(t *testing.T) {
	a, _ := New("a")
	b, _ := New("b")
	frozen := time.UnixMilli(1_800_000_000_000)
	a.now = func() time.Time { return frozen.Add(time.Hour) } // a's clock is ahead
	b.now = func() time.Time { return frozen }
	theirs := a.Now()
	b.Observe(theirs)
	if mine := b.Now(); Compare(mine, theirs) <= 0 {
		t.Fatalf("edit after seeing %s got %s", theirs, mine)
	}
}

func TestSameInstantDifferentNodesNeverEqual(t *testing.T) {
	a, _ := New("a")
	b, _ := New("b")
	f := time.UnixMilli(1_800_000_000_000)
	a.now, b.now = func() time.Time { return f }, func() time.Time { return f }
	if a.Now() == b.Now() {
		t.Fatal("two nodes produced identical stamps")
	}
}

func TestStringOrderMatchesNumericOrder(t *testing.T) {
	small := Stamp("0000000000fff-0000-a")
	big := Stamp("00000000010000-0000-a"[1:]) // 13 digits, one hex digit larger
	if Compare(small, big) >= 0 {
		t.Fatalf("%s should sort before %s", small, big)
	}
}

func TestValidate(t *testing.T) {
	now := time.UnixMilli(1_800_000_000_000)
	c, _ := New("a")
	c.now = func() time.Time { return now }
	ok := c.Now()
	if err := Validate(ok, now, 24*time.Hour); err != nil {
		t.Errorf("good stamp rejected: %v", err)
	}
	c.now = func() time.Time { return now.Add(48 * time.Hour) }
	if err := Validate(c.Now(), now, 24*time.Hour); err == nil {
		t.Error("stamp 48h in the future accepted")
	}
	for _, bad := range []Stamp{"", "nonsense", "0000000000001-0000", "ZZZZZZZZZZZZZ-0000-a", "0000000000001-0000-UPPER"} {
		if err := Validate(bad, now, time.Hour); err == nil {
			t.Errorf("malformed %q accepted", bad)
		}
	}
}

func TestNodeValidation(t *testing.T) {
	for _, bad := range []string{"", "has-dash", "UPPER", "waytoolongwaytoolongwaytoolongwaytoolong"} {
		if _, err := New(bad); err == nil {
			t.Errorf("node %q accepted", bad)
		}
	}
}

func TestCounterOverflowStaysAValidStamp(t *testing.T) {
	c, _ := New("a")
	frozen := time.UnixMilli(1_800_000_000_000)
	c.now = func() time.Time { return frozen }
	var prev Stamp
	for i := 0; i < 70000; i++ { // more than 0xffff in one millisecond
		s := c.Now()
		if _, _, _, err := Parse(s); err != nil {
			t.Fatalf("call %d produced an invalid stamp %q: %v", i, s, err)
		}
		if prev != "" && Compare(s, prev) <= 0 {
			t.Fatalf("call %d not increasing: %s then %s", i, prev, s)
		}
		prev = s
	}
}

func TestAMalformedStampHasNoNode(t *testing.T) {
	if n := Stamp("garbage").Node(); n != "" {
		t.Fatalf("got %q", n)
	}
}
