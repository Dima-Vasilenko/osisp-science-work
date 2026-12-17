package process

import (
	"strings"
	"testing"
)

// rest tokens after the closing ')' are /proc/<pid>/stat fields 3..24.
const restFields = "S 1 123 123 0 -1 4194560 100 0 0 0 10 20 0 0 20 5 6 0 12345 1000000 250"

func TestParseStatHandlesParensInComm(t *testing.T) {
	s := "4242 (my (weird) cmd) " + restFields + "\n"
	st, err := parseStat(s)
	if err != nil {
		t.Fatal(err)
	}
	if st.comm != "my (weird) cmd" {
		t.Errorf("comm = %q", st.comm)
	}
	if st.state != "S" {
		t.Errorf("state = %q", st.state)
	}
	if st.ppid != 1 {
		t.Errorf("ppid = %d", st.ppid)
	}
	if st.utime != 10 || st.stime != 20 {
		t.Errorf("utime/stime = %d/%d", st.utime, st.stime)
	}
	if st.nice != 5 {
		t.Errorf("nice = %d, want 5", st.nice)
	}
	if st.numThreads != 6 {
		t.Errorf("numThreads = %d, want 6", st.numThreads)
	}
	if st.startTicks != 12345 {
		t.Errorf("startTicks = %d", st.startTicks)
	}
	if st.vsize != 1000000 {
		t.Errorf("vsize = %d", st.vsize)
	}
	if st.rssPages != 250 {
		t.Errorf("rssPages = %d", st.rssPages)
	}
}

func TestParseStatRejectsShort(t *testing.T) {
	if _, err := parseStat("1 (x) S 1 2"); err == nil {
		t.Fatal("expected error for truncated stat")
	}
}

func TestParseStatRejectsMalformed(t *testing.T) {
	if _, err := parseStat("no parentheses here"); err == nil {
		t.Fatal("expected error for stat without comm")
	}
}

func TestParseStatSimpleName(t *testing.T) {
	s := "7 (bash) " + strings.Repeat("0 ", 22)
	if _, err := parseStat(s); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
