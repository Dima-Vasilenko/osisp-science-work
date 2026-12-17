// Package cpu parses /proc/stat and computes CPU utilisation from the
// difference between two cumulative counter snapshots.
package cpu

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"linux-resource-monitor/internal/domain"
)

type times struct {
	user, nice, system, idle, iowait, irq, softirq, steal uint64
}

func (t times) total() uint64 {
	return t.user + t.nice + t.system + t.idle + t.iowait + t.irq + t.softirq + t.steal
}

func (t times) idleAll() uint64 { return t.idle + t.iowait }

// Sample stores the aggregate and per-core deltas for one measurement.
type Sample struct {
	Aggregate domain.CPUStats
	// first is true when there was no previous sample to diff against.
	First bool
}

type Collector struct {
	procRoot  string
	sysRoot   string
	mu        sync.Mutex
	prevAgg   *times
	prevCores map[int]*times
	prevAt    time.Time
	now       func() time.Time
}

func New(procRoot, sysRoot string) *Collector {
	c := &Collector{
		procRoot:  procRoot,
		sysRoot:   sysRoot,
		prevCores: map[int]*times{},
		now:       time.Now,
	}
	// Establish a baseline so the first measured interval is meaningful.
	if agg, cores, err := c.readStat(); err == nil {
		c.prevAgg = &agg
		c.prevCores = cores
		c.prevAt = c.now()
	}
	return c
}

func (c *Collector) Sample() (domain.CPUStats, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now()
	agg, cores, err := c.readStat()
	if err != nil {
		return domain.CPUStats{}, err
	}
	out := domain.CPUStats{LogicalCores: len(cores)}
	if ld, err := readLoadAvg(filepath.Join(c.procRoot, "loadavg")); err == nil {
		out.LoadAvg = ld
	}
	if up, err := readUptime(filepath.Join(c.procRoot, "uptime")); err == nil {
		out.UptimeSeconds = up
	}

	if c.prevAgg == nil {
		c.prevAgg = &agg
		c.prevCores = cores
		c.prevAt = now
		out.PerCore = make([]domain.CPUCore, 0, len(cores))
		for id := range cores {
			out.PerCore = append(out.PerCore, domain.CPUCore{ID: id})
		}
		return out, nil
	}

	dt := now.Sub(c.prevAt).Seconds()
	if dt <= 0 {
		dt = 0.001
	}
	out.IntervalSeconds = dt
	out.UsagePercent = usageBetween(*c.prevAgg, agg)
	out.Breakdown = breakdownBetween(*c.prevAgg, agg, dt)
	out.PerCore = make([]domain.CPUCore, 0, len(cores))
	for id, cur := range cores {
		s := domain.CPUCore{ID: id}
		if p, ok := c.prevCores[id]; ok {
			s.UsagePercent = usageBetween(*p, *cur)
		}
		out.PerCore = append(out.PerCore, s)
	}
	// Sort cores by ID for stable output.
	sortCores(out.PerCore)

	c.prevAgg = &agg
	c.prevCores = cores
	c.prevAt = now
	return out, nil
}

func usageBetween(prev, cur times) float64 {
	pt, ct := prev.total(), cur.total()
	if ct <= pt {
		return 0
	}
	totalDelta := float64(ct - pt)
	idleDelta := float64(cur.idleAll() - prev.idleAll())
	busy := totalDelta - idleDelta
	if busy < 0 {
		busy = 0
	}
	return clamp(busy/totalDelta*100, 0, 100)
}

func breakdownBetween(prev, cur times, dt float64) domain.CPUBreakdown {
	pt, ct := prev.total(), cur.total()
	if ct <= pt {
		return domain.CPUBreakdown{}
	}
	scaled := func(curv, prevv uint64) float64 {
		return float64(curv-prevv) / float64(ct-pt) * 100
	}
	// Note: user/nice from /proc/stat already include guest time.
	return domain.CPUBreakdown{
		User:    scaled(cur.user, prev.user),
		Nice:    scaled(cur.nice, prev.nice),
		System:  scaled(cur.system, prev.system),
		Idle:    scaled(cur.idle, prev.idle),
		IOWait:  scaled(cur.iowait, prev.iowait),
		IRQ:     scaled(cur.irq, prev.irq),
		SoftIRQ: scaled(cur.softirq, prev.softirq),
		Steal:   scaled(cur.steal, prev.steal),
	}
}

func (c *Collector) readStat() (times, map[int]*times, error) {
	path := filepath.Join(c.procRoot, "stat")
	f, err := os.Open(path)
	if err != nil {
		return times{}, nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	var agg times
	cores := map[int]*times{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "cpu") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		t, err := parseTimes(fields[1:])
		if err != nil {
			continue
		}
		if fields[0] == "cpu" {
			agg = t
			continue
		}
		id, err := strconv.Atoi(strings.TrimPrefix(fields[0], "cpu"))
		if err != nil {
			continue
		}
		tt := t
		cores[id] = &tt
	}
	if err := sc.Err(); err != nil {
		return times{}, nil, fmt.Errorf("scan %s: %w", path, err)
	}
	if len(cores) == 0 {
		return times{}, nil, fmt.Errorf("no cpu lines in %s", path)
	}
	return agg, cores, nil
}

func parseTimes(vals []string) (times, error) {
	var t times
	dest := []*uint64{&t.user, &t.nice, &t.system, &t.idle, &t.iowait, &t.irq, &t.softirq, &t.steal}
	for i := 0; i < len(dest) && i < len(vals); i++ {
		v, err := strconv.ParseUint(vals[i], 10, 64)
		if err != nil {
			return times{}, err
		}
		*dest[i] = v
	}
	return t, nil
}

func readLoadAvg(path string) ([3]float64, error) {
	var out [3]float64
	data, err := os.ReadFile(path)
	if err != nil {
		return out, err
	}
	fields := strings.Fields(string(data))
	if len(fields) < 3 {
		return out, fmt.Errorf("short loadavg")
	}
	for i := 0; i < 3; i++ {
		v, err := strconv.ParseFloat(fields[i], 64)
		if err != nil {
			return out, err
		}
		out[i] = v
	}
	return out, nil
}

func readUptime(path string) (float64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0, fmt.Errorf("empty uptime")
	}
	return strconv.ParseFloat(fields[0], 64)
}

func sortCores(cores []domain.CPUCore) {
	for i := 1; i < len(cores); i++ {
		for j := i; j > 0 && cores[j-1].ID > cores[j].ID; j-- {
			cores[j-1], cores[j] = cores[j], cores[j-1]
		}
	}
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
