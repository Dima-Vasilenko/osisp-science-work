// Package network parses /proc/net/dev and computes throughput from counter
// deltas between samples.
package network

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"linux-resource-monitor/internal/domain"
)

type counters struct {
	rxBytes, txBytes     uint64
	rxPackets, txPackets uint64
}

type Collector struct {
	procRoot string
	mu       sync.Mutex
	prev     map[string]counters
	prevAt   time.Time
	now      func() time.Time
}

func New(procRoot string) *Collector {
	c := &Collector{procRoot: procRoot, now: time.Now}
	if cur, err := c.readDev(); err == nil {
		c.prev = cur
		c.prevAt = c.now()
	}
	return c
}

func (c *Collector) Sample() (domain.NetworkStats, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	cur, err := c.readDev()
	if err != nil {
		return domain.NetworkStats{}, err
	}
	dt := now.Sub(c.prevAt).Seconds()
	if dt <= 0 {
		dt = 0.001
	}
	out := domain.NetworkStats{Interfaces: make([]domain.NetInterface, 0, len(cur))}
	for name, cc := range cur {
		iface := domain.NetInterface{
			Name:           name,
			TotalRxBytes:   cc.rxBytes,
			TotalTxBytes:   cc.txBytes,
			TotalRxPackets: cc.rxPackets,
			TotalTxPackets: cc.txPackets,
		}
		if p, ok := c.prev[name]; ok {
			if cc.rxBytes >= p.rxBytes {
				iface.RxBytesPerSec = float64(cc.rxBytes-p.rxBytes) / dt
			}
			if cc.txBytes >= p.txBytes {
				iface.TxBytesPerSec = float64(cc.txBytes-p.txBytes) / dt
			}
		}
		out.Interfaces = append(out.Interfaces, iface)
		if name != "lo" {
			out.TotalRxBytesPerSec += iface.RxBytesPerSec
			out.TotalTxBytesPerSec += iface.TxBytesPerSec
		}
	}
	sort.Slice(out.Interfaces, func(i, j int) bool { return out.Interfaces[i].Name < out.Interfaces[j].Name })
	c.prev = cur
	c.prevAt = now
	return out, nil
}

func (c *Collector) readDev() (map[string]counters, error) {
	path := filepath.Join(c.procRoot, "net", "dev")
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	out := map[string]counters{}
	sc := bufio.NewScanner(f)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := sc.Text()
		if lineNo <= 2 {
			continue // headers
		}
		name, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		fields := strings.Fields(rest)
		if len(fields) < 16 {
			continue
		}
		parse := func(i int) uint64 {
			v, _ := strconv.ParseUint(fields[i], 10, 64)
			return v
		}
		out[name] = counters{
			rxBytes:   parse(0),
			rxPackets: parse(1),
			txBytes:   parse(8),
			txPackets: parse(9),
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("scan net/dev: %w", err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no interfaces in %s", path)
	}
	return out, nil
}
