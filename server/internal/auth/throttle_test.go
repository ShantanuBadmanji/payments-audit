package auth

import (
	"testing"
	"time"
)

func TestThrottle(t *testing.T) {
	now := time.Date(2026, 3, 8, 10, 0, 0, 0, time.UTC)
	th := NewThrottle(3, 15*time.Minute)
	th.now = func() time.Time { return now }

	for range 2 {
		th.Fail("a@x")
	}
	if _, blocked := th.Blocked("a@x"); blocked {
		t.Fatal("blocked after 2 of 3 failures")
	}
	th.Fail("a@x")
	if left, blocked := th.Blocked("a@x"); !blocked || left != 15*time.Minute {
		t.Fatalf("after 3 failures: blocked %v for %v", blocked, left)
	}
	if _, blocked := th.Blocked("b@x"); blocked {
		t.Fatal("another key is blocked too")
	}

	// The block lifts once the first failure is a window old.
	now = now.Add(15 * time.Minute)
	if _, blocked := th.Blocked("a@x"); blocked {
		t.Fatal("still blocked after the window")
	}

	// Old failures expire instead of adding up.
	th.Fail("c@x")
	th.Fail("c@x")
	now = now.Add(20 * time.Minute)
	th.Fail("c@x")
	if _, blocked := th.Blocked("c@x"); blocked {
		t.Fatal("failures from different windows added up")
	}

	// Success clears the count.
	th.Fail("d@x")
	th.Fail("d@x")
	th.Reset("d@x")
	th.Fail("d@x")
	if _, blocked := th.Blocked("d@x"); blocked {
		t.Fatal("reset did not clear the failures")
	}

	// Expired keys are swept away.
	now = now.Add(time.Hour)
	th.Fail("e@x")
	if len(th.fails) != 1 {
		t.Errorf("%d keys kept after a sweep, want 1", len(th.fails))
	}
}
