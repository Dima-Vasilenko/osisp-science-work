package memory

import (
	"os"
	"path/filepath"
	"testing"
)

func writeMeminfo(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "meminfo"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestSampleDerivesUsage(t *testing.T) {
	dir := writeMeminfo(t, `MemTotal:       16000000 kB
MemFree:         1000000 kB
MemAvailable:    4000000 kB
Buffers:          500000 kB
Cached:          2000000 kB
SwapTotal:       2000000 kB
SwapFree:        1500000 kB
`)
	got, err := New(dir).Sample()
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 16_000_000*1024 {
		t.Errorf("total = %d", got.Total)
	}
	if got.Used != 12_000_000*1024 {
		t.Errorf("used = %d, want 12 GiB in bytes", got.Used)
	}
	if got.UsagePercent < 74.99 || got.UsagePercent > 75.01 {
		t.Errorf("usage = %v, want 75", got.UsagePercent)
	}
	if got.SwapUsed != 500_000*1024 {
		t.Errorf("swap used = %d", got.SwapUsed)
	}
	if got.SwapPercent < 24.99 || got.SwapPercent > 25.01 {
		t.Errorf("swap percent = %v, want 25", got.SwapPercent)
	}
}

func TestSampleFallsBackWithoutMemAvailable(t *testing.T) {
	dir := writeMeminfo(t, `MemTotal: 1000 kB
MemFree: 100 kB
Buffers: 100 kB
Cached: 300 kB
`)
	got, err := New(dir).Sample()
	if err != nil {
		t.Fatal(err)
	}
	// available = free+buffers+cached = 500 kB, used = 500 kB -> 50%
	if got.Available != 500*1024 {
		t.Errorf("available = %d", got.Available)
	}
	if got.UsagePercent < 49.99 || got.UsagePercent > 50.01 {
		t.Errorf("usage = %v, want 50", got.UsagePercent)
	}
}

func TestMissingMeminfo(t *testing.T) {
	if _, err := New(t.TempDir()).Sample(); err == nil {
		t.Fatal("expected error for missing meminfo")
	}
}
