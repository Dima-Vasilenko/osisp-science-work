package analytics

import (
	"testing"
	"time"

	"linux-resource-monitor/internal/domain"
)

const megabytes = 1024 * 1024

func baseConfig() domain.AnalyticsConfig {
	return domain.AnalyticsConfig{
		CPUThresholdPercent:        80,
		CPUSustainSamples:          2,
		MemoryThresholdPercent:     90,
		ProcessCPUThresholdPercent: 60,
		MemoryGrowthMBPerMin:       50,
		MemoryGrowthSamples:        3,
		DiskReadMBPerSec:           1000,
		DiskWriteMBPerSec:          1000,
		NetworkMBPerSec:            1000,
		CooldownSeconds:            60,
	}
}

func hasRule(findings []domain.Finding, rule string) bool {
	for _, f := range findings {
		if f.RuleID == rule {
			return true
		}
	}
	return false
}

func snapAt(t time.Time, cpu, mem float64) domain.SystemSnapshot {
	return domain.SystemSnapshot{
		Timestamp: t,
		CPU:       domain.CPUStats{UsagePercent: cpu},
		Memory:    domain.MemoryStats{UsagePercent: mem},
	}
}

func TestHighCPUSustained(t *testing.T) {
	e := New(baseConfig())
	start := time.Now()
	if got := e.Update(snapAt(start, 90, 50), nil); hasRule(got, "high_cpu") {
		t.Fatal("high_cpu fired on first sample; sustain is 2")
	}
	if got := e.Update(snapAt(start.Add(time.Second), 92, 50), nil); !hasRule(got, "high_cpu") {
		t.Fatal("high_cpu did not fire on second sustained sample")
	}
}

func TestHighCPUNotSustained(t *testing.T) {
	e := New(baseConfig())
	start := time.Now()
	for i := 0; i < 5; i++ {
		got := e.Update(snapAt(start.Add(time.Duration(i)*time.Second), 50, 50), nil)
		if len(got) != 0 {
			t.Fatalf("unexpected findings at low load: %+v", got)
		}
	}
}

func TestHighMemory(t *testing.T) {
	e := New(baseConfig())
	got := e.Update(snapAt(time.Now(), 10, 95), nil)
	if !hasRule(got, "high_memory") {
		t.Fatal("high_memory did not fire")
	}
	for _, f := range got {
		if f.RuleID == "high_memory" && f.Severity != domain.SeverityCritical {
			t.Errorf("severity = %s, want critical for >=95%%", f.Severity)
		}
	}
}

func TestProcessHighCPU(t *testing.T) {
	e := New(baseConfig())
	start := time.Now()
	procs := []domain.ProcessInfo{{PID: 555, Name: "worker", CPUPercent: 75}}
	if got := e.Update(snapAt(start, 10, 10), procs); hasRule(got, "process_high_cpu") {
		t.Fatal("process_high_cpu fired too early")
	}
	got := e.Update(snapAt(start.Add(time.Second), 10, 10), procs)
	if !hasRule(got, "process_high_cpu") {
		t.Fatal("process_high_cpu did not fire after sustain")
	}
}

func TestProcessMemoryGrowth(t *testing.T) {
	e := New(baseConfig())
	start := time.Now()
	var emitted bool
	for i := 0; i < 3; i++ {
		procs := []domain.ProcessInfo{{PID: 77, Name: "leaky", RSS: uint64(100+i*50) * megabytes}}
		got := e.Update(snapAt(start.Add(time.Duration(i)*10*time.Second), 5, 20), procs)
		if hasRule(got, "process_memory_growth") {
			emitted = true
		}
	}
	if !emitted {
		t.Fatal("process_memory_growth did not fire for a steep RSS slope")
	}
}

func TestSlopeMBPerMin(t *testing.T) {
	t0 := time.Unix(0, 0)
	pts := []rssPoint{
		{at: t0, rss: 100 * megabytes},
		{at: t0.Add(30 * time.Second), rss: 200 * megabytes},
		{at: t0.Add(60 * time.Second), rss: 300 * megabytes},
	}
	got := slopeMBPerMin(pts)
	if got < 199.9 || got > 200.1 {
		t.Errorf("slope = %v, want ~200 MB/min", got)
	}
	if slopeMBPerMin(nil) != 0 || slopeMBPerMin(pts[:1]) != 0 {
		t.Error("slope with <2 points should be 0")
	}
}

func TestCooldownSuppressesRepeat(t *testing.T) {
	e := New(baseConfig())
	start := time.Now()
	e.Update(snapAt(start, 10, 95), nil)
	got := e.Update(snapAt(start.Add(time.Second), 10, 95), nil)
	if hasRule(got, "high_memory") {
		t.Fatal("high_memory should be suppressed by cooldown")
	}
}
