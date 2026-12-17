package cpu

import (
	"math"
	"testing"
)

func approx(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestUsageBetween(t *testing.T) {
	prev := times{user: 100, system: 100, idle: 800}
	cur := times{user: 150, system: 150, idle: 900}
	// delta total = 200, idle delta = 100, busy = 100 -> 50%
	if got := usageBetween(prev, cur); !approx(got, 50) {
		t.Fatalf("usage = %v, want 50", got)
	}
}

func TestUsageBetweenCountsIOWaitAsIdle(t *testing.T) {
	prev := times{user: 0, idle: 500, iowait: 500}
	cur := times{user: 100, idle: 500, iowait: 500}
	// total delta = 100 busy -> 100%
	if got := usageBetween(prev, cur); !approx(got, 100) {
		t.Fatalf("usage = %v, want 100", got)
	}
	prev2 := times{idle: 500, iowait: 500}
	cur2 := times{idle: 500, iowait: 600}
	if got := usageBetween(prev2, cur2); !approx(got, 0) {
		t.Fatalf("iowait-only usage = %v, want 0", got)
	}
}

func TestUsageBetweenResetAndZero(t *testing.T) {
	if got := usageBetween(times{user: 100}, times{user: 50}); got != 0 {
		t.Fatalf("counter reset usage = %v, want 0", got)
	}
	if got := usageBetween(times{}, times{}); got != 0 {
		t.Fatalf("empty usage = %v, want 0", got)
	}
}

func TestBreakdownBetween(t *testing.T) {
	prev := times{user: 0, nice: 0, system: 0, idle: 0, iowait: 0}
	cur := times{user: 100, nice: 20, system: 30, idle: 800, iowait: 50}
	b := breakdownBetween(prev, cur, 1)
	if !approx(b.User, 10) {
		t.Errorf("user = %v, want 10", b.User)
	}
	if !approx(b.Nice, 2) {
		t.Errorf("nice = %v, want 2", b.Nice)
	}
	if !approx(b.System, 3) {
		t.Errorf("system = %v, want 3", b.System)
	}
	if !approx(b.Idle, 80) {
		t.Errorf("idle = %v, want 80", b.Idle)
	}
	if !approx(b.IOWait, 5) {
		t.Errorf("iowait = %v, want 5", b.IOWait)
	}
}

func TestParseTimes(t *testing.T) {
	tm, err := parseTimes([]string{"10", "2", "3", "4", "5", "6", "7", "8"})
	if err != nil {
		t.Fatal(err)
	}
	if tm.user != 10 || tm.steal != 8 || tm.total() != 45 {
		t.Fatalf("unexpected times: %+v total=%d", tm, tm.total())
	}
}
