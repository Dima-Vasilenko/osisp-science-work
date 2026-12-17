package processmgr

import (
	"os"
	"testing"
)

func TestSetPriorityRejectsCriticalPID(t *testing.T) {
	m := New("/proc")
	if _, err := m.SetPriority(1, 5); err == nil {
		t.Fatal("expected refusal to reprioritise PID 1")
	}
	if _, err := m.SetPriority(0, 5); err == nil {
		t.Fatal("expected error for pid 0")
	}
}

func TestSetPriorityRangeValidation(t *testing.T) {
	m := New("/proc")
	for _, nice := range []int{-21, 20} {
		if _, err := m.SetPriority(os.Getpid(), nice); err == nil {
			t.Errorf("expected error for nice=%d", nice)
		}
	}
}

func TestSignalAllowList(t *testing.T) {
	m := New("/proc")
	if err := m.Signal(os.Getpid(), "SIGFOO"); err == nil {
		t.Fatal("expected unknown signal to be rejected")
	}
	if err := m.Signal(os.Getpid(), "SIGSEGV"); err == nil {
		t.Fatal("SIGSEGV must not be allowed")
	}
	// Critical process must be refused even with an allowed signal.
	if err := m.Signal(1, "SIGTERM"); err == nil {
		t.Fatal("expected refusal to signal PID 1")
	}
}

func TestGetPrioritySelf(t *testing.T) {
	m := New("/proc")
	nice, err := m.GetPriority(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if nice < -20 || nice > 19 {
		t.Errorf("nice = %d out of range", nice)
	}
}
