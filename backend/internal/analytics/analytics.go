// Package analytics implements an explainable, rule-based performance problem
// detector. Rules require the condition to hold for several consecutive samples
// to reduce false positives, and each finding carries the measured value, the
// threshold, and the reasoning used.
package analytics

import (
	"fmt"
	"sort"
	"sync"
	"time"

	"linux-resource-monitor/internal/domain"
)

type procState struct {
	cpuStreak int
	rssHist   []rssPoint
}

type rssPoint struct {
	at  time.Time
	rss uint64
}

type Engine struct {
	mu  sync.Mutex
	cfg domain.AnalyticsConfig
	now func() time.Time

	cpuStreak  int
	memStreak  int
	diskStreak int
	netStreak  int

	cpuHist  []float64
	memHist  []float64
	diskHist []float64
	netHist  []float64

	procs map[int]*procState

	lastEmit map[string]time.Time
}

func New(cfg domain.AnalyticsConfig) *Engine {
	cfg = normalizeConfig(cfg)
	return &Engine{
		cfg:      cfg,
		now:      time.Now,
		procs:    map[int]*procState{},
		lastEmit: map[string]time.Time{},
	}
}

func normalizeConfig(c domain.AnalyticsConfig) domain.AnalyticsConfig {
	if c.CPUThresholdPercent <= 0 {
		c.CPUThresholdPercent = 85
	}
	if c.CPUSustainSamples <= 0 {
		c.CPUSustainSamples = 3
	}
	if c.MemoryThresholdPercent <= 0 {
		c.MemoryThresholdPercent = 90
	}
	if c.ProcessCPUThresholdPercent <= 0 {
		c.ProcessCPUThresholdPercent = 60
	}
	if c.MemoryGrowthMBPerMin <= 0 {
		c.MemoryGrowthMBPerMin = 50
	}
	if c.MemoryGrowthSamples <= 0 {
		c.MemoryGrowthSamples = 5
	}
	if c.DiskReadMBPerSec <= 0 {
		c.DiskReadMBPerSec = 200
	}
	if c.DiskWriteMBPerSec <= 0 {
		c.DiskWriteMBPerSec = 200
	}
	if c.NetworkMBPerSec <= 0 {
		c.NetworkMBPerSec = 100
	}
	if c.CooldownSeconds <= 0 {
		c.CooldownSeconds = 60
	}
	return c
}

func (e *Engine) Config() domain.AnalyticsConfig {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg
}

func (e *Engine) SetConfig(c domain.AnalyticsConfig) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.cfg = normalizeConfig(c)
}

const mb = 1024 * 1024

// Update processes one sampling tick and returns newly emitted findings.
func (e *Engine) Update(snap domain.SystemSnapshot, procs []domain.ProcessInfo) []domain.Finding {
	e.mu.Lock()
	defer e.mu.Unlock()

	now := snap.Timestamp
	if now.IsZero() {
		now = e.now()
	}

	var findings []domain.Finding

	// --- Aggregate CPU sustained high ---
	if snap.CPU.UsagePercent >= e.cfg.CPUThresholdPercent {
		e.cpuStreak++
	} else {
		e.cpuStreak = 0
	}
	if e.cpuStreak >= e.cfg.CPUSustainSamples {
		sev := domain.SeverityWarning
		if snap.CPU.UsagePercent >= 95 {
			sev = domain.SeverityCritical
		}
		f := domain.Finding{
			RuleID:         "high_cpu",
			Type:           "cpu",
			Severity:       sev,
			MeasuredValue:  round2(snap.CPU.UsagePercent),
			Threshold:      e.cfg.CPUThresholdPercent,
			Unit:           "%",
			Message:        fmt.Sprintf("Aggregate CPU usage is %.1f%% for %d consecutive samples (threshold %.0f%%).", snap.CPU.UsagePercent, e.cpuStreak, e.cfg.CPUThresholdPercent),
			Recommendation: "Inspect the highest-CPU processes on the Processes page, then lower their scheduling priority (renice) or place them in a CPU-limited cgroup.",
			Explanation:    fmt.Sprintf("Rule high_cpu: /proc/stat delta busy ratio was >= %.0f%% for >= %d consecutive samples. High CPU use alone does not prove a fault; it identifies where to look.", e.cfg.CPUThresholdPercent, e.cfg.CPUSustainSamples),
		}
		if e.emitAllowed("high_cpu", now) {
			f.Timestamp = now
			f.Active = true
			findings = append(findings, f)
		}
	}

	// --- Memory high ---
	if snap.Memory.UsagePercent >= e.cfg.MemoryThresholdPercent {
		e.memStreak++
	} else {
		e.memStreak = 0
	}
	if e.memStreak >= 1 {
		sev := domain.SeverityWarning
		if snap.Memory.UsagePercent >= 95 {
			sev = domain.SeverityCritical
		}
		f := domain.Finding{
			RuleID:         "high_memory",
			Type:           "memory",
			Severity:       sev,
			MeasuredValue:  round2(snap.Memory.UsagePercent),
			Threshold:      e.cfg.MemoryThresholdPercent,
			Unit:           "%",
			Message:        fmt.Sprintf("Memory usage is %.1f%% (%.1f GiB used of %.1f GiB).", snap.Memory.UsagePercent, float64(snap.Memory.Used)/1024/1024/1024, float64(snap.Memory.Total)/1024/1024/1024),
			Recommendation: "Review processes with large RSS, check for memory growth, and consider limiting memory of non-critical workloads via cgroups v2 memory.max.",
			Explanation:    fmt.Sprintf("Rule high_memory: MemTotal-MemAvailable derived usage exceeded %.0f%% (as reported by /proc/meminfo).", e.cfg.MemoryThresholdPercent),
		}
		if e.emitAllowed("high_memory", now) {
			f.Timestamp = now
			f.Active = true
			findings = append(findings, f)
		}
	}

	// --- Disk IO sustained high ---
	var readBps, writeBps float64
	for _, io := range snap.Disk.IOs {
		readBps += io.ReadBytesPerSec
		writeBps += io.WriteBytesPerSec
	}
	diskHigh := readBps >= e.cfg.DiskReadMBPerSec*mb || writeBps >= e.cfg.DiskWriteMBPerSec*mb
	if diskHigh {
		e.diskStreak++
	} else {
		e.diskStreak = 0
	}
	if e.diskStreak >= e.cfg.CPUSustainSamples {
		measured := max(readBps, writeBps) / mb
		threshold := e.cfg.DiskReadMBPerSec
		if writeBps > readBps {
			threshold = e.cfg.DiskWriteMBPerSec
		}
		f := domain.Finding{
			RuleID:         "high_disk_io",
			Type:           "disk",
			Severity:       domain.SeverityWarning,
			MeasuredValue:  round2(measured),
			Threshold:      threshold,
			Unit:           "MB/s",
			Message:        fmt.Sprintf("Disk IO is high: read %.1f MB/s, write %.1f MB/s for %d consecutive samples.", readBps/mb, writeBps/mb, e.diskStreak),
			Recommendation: "Check which processes perform heavy disk IO. Lower their priority or use the io cgroup controller; verify the disk is not failing.",
			Explanation:    fmt.Sprintf("Rule high_disk_io: /proc/diskstats sector-counter deltas over the interval exceeded %.0f MB/s read or %.0f MB/s write for >= %d samples.", e.cfg.DiskReadMBPerSec, e.cfg.DiskWriteMBPerSec, e.cfg.CPUSustainSamples),
		}
		if e.emitAllowed("high_disk_io", now) {
			f.Timestamp = now
			f.Active = true
			findings = append(findings, f)
		}
	}

	// --- Network sustained high ---
	netBps := snap.Network.TotalRxBytesPerSec + snap.Network.TotalTxBytesPerSec
	if netBps >= e.cfg.NetworkMBPerSec*mb {
		e.netStreak++
	} else {
		e.netStreak = 0
	}
	if e.netStreak >= e.cfg.CPUSustainSamples {
		f := domain.Finding{
			RuleID:         "high_network",
			Type:           "network",
			Severity:       domain.SeverityWarning,
			MeasuredValue:  round2(netBps / mb),
			Threshold:      e.cfg.NetworkMBPerSec,
			Unit:           "MB/s",
			Message:        fmt.Sprintf("Network throughput is %.1f MB/s for %d consecutive samples.", netBps/mb, e.netStreak),
			Recommendation: "Identify the process generating traffic and verify it is expected; apply a bandwidth policy if it is a background task.",
			Explanation:    fmt.Sprintf("Rule high_network: /proc/net/dev byte-counter deltas (rx+tx, excluding loopback) exceeded %.0f MB/s for >= %d samples.", e.cfg.NetworkMBPerSec, e.cfg.CPUSustainSamples),
		}
		if e.emitAllowed("high_network", now) {
			f.Timestamp = now
			f.Active = true
			findings = append(findings, f)
		}
	}

	// --- Per-process rules ---
	seen := map[int]struct{}{}
	for i := range procs {
		p := &procs[i]
		seen[p.PID] = struct{}{}
		st := e.procs[p.PID]
		if st == nil {
			st = &procState{}
			e.procs[p.PID] = st
		}
		// process high CPU sustained
		if p.CPUPercent >= e.cfg.ProcessCPUThresholdPercent {
			st.cpuStreak++
		} else {
			st.cpuStreak = 0
		}
		if st.cpuStreak >= e.cfg.CPUSustainSamples {
			key := fmt.Sprintf("process_high_cpu:%d", p.PID)
			if e.emitAllowed(key, now) {
				f := domain.Finding{
					RuleID:         "process_high_cpu",
					Type:           "process",
					Severity:       domain.SeverityWarning,
					PID:            p.PID,
					ProcessName:    p.Name,
					MeasuredValue:  round2(p.CPUPercent),
					Threshold:      e.cfg.ProcessCPUThresholdPercent,
					Unit:           "%",
					Message:        fmt.Sprintf("Process %s (PID %d) used %.1f%% of one CPU for %d consecutive samples.", p.Name, p.PID, p.CPUPercent, st.cpuStreak),
					Recommendation: "If this is a background task, lower its priority with renice or constrain it with a cgroups v2 cpu.max limit.",
					Explanation:    fmt.Sprintf("Rule process_high_cpu: per-process CPU time delta (utime+stime from /proc/%d/stat) normalised to one logical CPU exceeded %.0f%% for >= %d samples.", p.PID, e.cfg.ProcessCPUThresholdPercent, e.cfg.CPUSustainSamples),
					Timestamp:      now,
					Active:         true,
				}
				findings = append(findings, f)
			}
		}

		// memory growth
		st.rssHist = append(st.rssHist, rssPoint{at: now, rss: p.RSS})
		maxHist := e.cfg.MemoryGrowthSamples
		if len(st.rssHist) > maxHist {
			st.rssHist = st.rssHist[len(st.rssHist)-maxHist:]
		}
		if len(st.rssHist) >= e.cfg.MemoryGrowthSamples {
			slope := slopeMBPerMin(st.rssHist)
			if slope >= e.cfg.MemoryGrowthMBPerMin {
				key := fmt.Sprintf("process_memory_growth:%d", p.PID)
				if e.emitAllowed(key, now) {
					f := domain.Finding{
						RuleID:         "process_memory_growth",
						Type:           "memory",
						Severity:       domain.SeverityWarning,
						PID:            p.PID,
						ProcessName:    p.Name,
						MeasuredValue:  round2(slope),
						Threshold:      e.cfg.MemoryGrowthMBPerMin,
						Unit:           "MB/min",
						Message:        fmt.Sprintf("Process %s (PID %d) RSS is growing at ~%.1f MB/min (now %.1f MB).", p.Name, p.PID, slope, float64(p.RSS)/mb),
						Recommendation: "Investigate the process for a memory leak, and consider a memory.max limit in a test cgroup to observe behaviour under pressure.",
						Explanation:    fmt.Sprintf("Rule process_memory_growth: least-squares slope of RSS from /proc/%d/stat over the last %d samples exceeded %.0f MB/min.", p.PID, e.cfg.MemoryGrowthSamples, e.cfg.MemoryGrowthMBPerMin),
						Timestamp:      now,
						Active:         true,
					}
					findings = append(findings, f)
				}
			}
		}
	}

	// Cleanup state for exited processes.
	for pid := range e.procs {
		if _, ok := seen[pid]; !ok {
			delete(e.procs, pid)
		}
	}

	// Watchdog: cap the cooldown memory.
	if len(e.lastEmit) > 4096 {
		cutoff := now.Add(-2 * time.Duration(e.cfg.CooldownSeconds) * time.Second)
		for k, t := range e.lastEmit {
			if t.Before(cutoff) {
				delete(e.lastEmit, k)
			}
		}
	}

	sort.Slice(findings, func(i, j int) bool { return findings[i].RuleID < findings[j].RuleID })
	return findings
}

func (e *Engine) emitAllowed(key string, now time.Time) bool {
	last, ok := e.lastEmit[key]
	if ok && now.Sub(last) < time.Duration(e.cfg.CooldownSeconds)*time.Second {
		return false
	}
	e.lastEmit[key] = now
	return true
}

func slopeMBPerMin(pts []rssPoint) float64 {
	if len(pts) < 2 {
		return 0
	}
	t0 := pts[0].at
	var sumX, sumY, sumXY, sumXX float64
	n := float64(len(pts))
	for _, p := range pts {
		x := p.at.Sub(t0).Minutes()
		y := float64(p.rss) / mb
		sumX += x
		sumY += y
		sumXY += x * y
		sumXX += x * x
	}
	denom := n*sumXX - sumX*sumX
	if denom == 0 {
		return 0
	}
	return (n*sumXY - sumX*sumY) / denom
}

func max(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func round2(v float64) float64 {
	return float64(int64(v*100+0.5)) / 100
}
