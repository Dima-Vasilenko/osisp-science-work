// Package memory parses /proc/meminfo and derives memory usage statistics.
package memory

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"linux-resource-monitor/internal/domain"
)

const kb = 1024

type Collector struct {
	procRoot string
}

func New(procRoot string) *Collector {
	return &Collector{procRoot: procRoot}
}

func (c *Collector) Sample() (domain.MemoryStats, error) {
	path := filepath.Join(c.procRoot, "meminfo")
	values, err := readMeminfo(path)
	if err != nil {
		return domain.MemoryStats{}, err
	}
	kbVal := func(key string) uint64 { return values[key] * kb }

	total := kbVal("MemTotal")
	free := kbVal("MemFree")
	available := kbVal("MemAvailable")
	buffers := kbVal("Buffers")
	cached := kbVal("Cached")
	swapTotal := kbVal("SwapTotal")
	swapFree := kbVal("SwapFree")

	// MemAvailable is the kernel's best estimate of memory available for new
	// workloads without swapping. Used = Total - Available (as reported by
	// `free`) is more accurate than Total - Free - Buffers - Cached.
	used := uint64(0)
	if total > available {
		used = total - available
	}
	if available == 0 {
		// Fallback for old kernels without MemAvailable.
		available = free + buffers + cached
		if total > available {
			used = total - available
		}
	}
	swapUsed := uint64(0)
	if swapTotal > swapFree {
		swapUsed = swapTotal - swapFree
	}

	out := domain.MemoryStats{
		Total:     total,
		Used:      used,
		Free:      free,
		Available: available,
		Buffers:   buffers,
		Cached:    cached,
		SwapTotal: swapTotal,
		SwapUsed:  swapUsed,
	}
	if total > 0 {
		out.UsagePercent = float64(used) / float64(total) * 100
	}
	if swapTotal > 0 {
		out.SwapPercent = float64(swapUsed) / float64(swapTotal) * 100
	}
	return out, nil
}

// readMeminfo returns values in kB keyed without the trailing colon.
func readMeminfo(path string) (map[string]uint64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	values := make(map[string]uint64, 64)
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		key, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		v, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			continue
		}
		values[key] = v
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("scan %s: %w", path, err)
	}
	if len(values) == 0 {
		return nil, fmt.Errorf("no meminfo values in %s", path)
	}
	return values, nil
}
