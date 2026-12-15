package ratelimit

import (
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func TestLimiterWindow(t *testing.T) {
	c := &clock{t: time.Unix(1_000_000, 0)}
	l := New(3, time.Minute)
	l.Now = c.now

	for i := range 3 {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatalf("attempt %d denied", i+1)
		}
	}
	ok, retry := l.Allow("a")
	if ok || retry != time.Minute {
		t.Fatalf("4th attempt: ok=%v retry=%v, want denied with 1m", ok, retry)
	}
	if ok, _ := l.Allow("b"); !ok {
		t.Fatal("other key must not be affected")
	}

	c.t = c.t.Add(40 * time.Second)
	if ok, retry := l.Check("a"); ok || retry != 20*time.Second {
		t.Fatalf("mid-window: ok=%v retry=%v", ok, retry)
	}
	c.t = c.t.Add(20 * time.Second)
	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("new window must allow again")
	}
}

func TestLimiterCheckDoesNotCount(t *testing.T) {
	l := New(1, time.Minute)
	for range 5 {
		if ok, _ := l.Check("a"); !ok {
			t.Fatal("Check must not count")
		}
	}
	l.Add("a")
	if ok, _ := l.Check("a"); ok {
		t.Fatal("limit reached, Check must deny")
	}
	l.Undo("a")
	if ok, _ := l.Check("a"); !ok {
		t.Fatal("Undo must give the attempt back")
	}
	l.Add("a")
	l.Reset("a")
	if ok, _ := l.Check("a"); !ok {
		t.Fatal("Reset must clear the key")
	}
}

func TestLimiterSweep(t *testing.T) {
	c := &clock{t: time.Unix(1_000_000, 0)}
	l := New(1, time.Minute)
	l.Now = c.now
	for _, k := range []string{"a", "b", "c"} {
		l.Add(k)
	}
	c.t = c.t.Add(2 * time.Minute)
	l.Add("d")
	if n := l.Len(); n != 1 {
		t.Fatalf("expired keys not swept: %d tracked", n)
	}
}
