// Package disk collects filesystem usage from /proc/mounts + statfs and IO
// throughput from /proc/diskstats using counter deltas.
package disk

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"linux-resource-monitor/internal/domain"
)

const sectorSize = 512

// pseudoFS lists filesystem types that do not represent real storage and whose
// usage is noisy or meaningless for a disk dashboard.
var pseudoFS = map[string]bool{
	"proc": true, "sysfs": true, "devtmpfs": true, "devpts": true,
	"cgroup": true, "cgroup2": true, "pstore": true, "securityfs": true,
	"debugfs": true, "tracefs": true, "configfs": true, "fusectl": true,
	"mqueue": true, "hugetlbfs": true, "bpf": true, "autofs": true,
	"binfmt_misc": true, "rpc_pipefs": true, "nsfs": true, "squashfs": true,
	"efivarfs": true, "ramfs": true, "zfs": false,
}

// skipDevices are virtual block devices excluded from IO accounting.
func skipDevice(name string) bool {
	for _, p := range []string{"loop", "ram", "fd", "sr"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

type counters struct {
	sectorsRead  uint64
	sectorsWrite uint64
	readOps      uint64
	writeOps     uint64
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
	if cur, err := c.readDiskstats(); err == nil {
		c.prev = cur
		c.prevAt = c.now()
	}
	return c
}

func (c *Collector) Sample() (domain.DiskStats, error) {
	out := domain.DiskStats{}
	mounts, err := c.readMounts()
	if err != nil {
		return out, err
	}
	out.Mounts = mounts

	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	cur, err := c.readDiskstats()
	if err != nil {
		return out, err
	}
	dt := now.Sub(c.prevAt).Seconds()
	if dt <= 0 {
		dt = 0.001
	}
	out.IOs = make([]domain.DiskIO, 0, len(cur))
	for dev, cc := range cur {
		io := domain.DiskIO{
			Device:          dev,
			TotalReadBytes:  cc.sectorsRead * sectorSize,
			TotalWriteBytes: cc.sectorsWrite * sectorSize,
		}
		if p, ok := c.prev[dev]; ok {
			// Guard against counter resets.
			if cc.sectorsRead >= p.sectorsRead {
				io.ReadBytesPerSec = float64(cc.sectorsRead-p.sectorsRead) * sectorSize / dt
			}
			if cc.sectorsWrite >= p.sectorsWrite {
				io.WriteBytesPerSec = float64(cc.sectorsWrite-p.sectorsWrite) * sectorSize / dt
			}
			if cc.readOps >= p.readOps {
				io.ReadOpsPerSec = float64(cc.readOps-p.readOps) / dt
			}
			if cc.writeOps >= p.writeOps {
				io.WriteOpsPerSec = float64(cc.writeOps-p.writeOps) / dt
			}
		}
		out.IOs = append(out.IOs, io)
	}
	sort.Slice(out.IOs, func(i, j int) bool { return out.IOs[i].Device < out.IOs[j].Device })
	c.prev = cur
	c.prevAt = now
	return out, nil
}

func (c *Collector) readMounts() ([]domain.DiskUsage, error) {
	path := filepath.Join(c.procRoot, "mounts")
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	seen := map[string]bool{}
	out := []domain.DiskUsage{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 3 {
			continue
		}
		device, mountpoint, fstype := fields[0], unescape(fields[1]), fields[2]
		if pseudoFS[fstype] {
			continue
		}
		if seen[mountpoint] {
			continue
		}
		var st syscall.Statfs_t
		if err := syscall.Statfs(mountpoint, &st); err != nil {
			continue
		}
		bsize := uint64(st.Bsize)
		total := st.Blocks * bsize
		avail := st.Bavail * bsize
		if total == 0 {
			continue
		}
		used := (st.Blocks - st.Bfree) * bsize
		du := domain.DiskUsage{
			Device:     device,
			Mountpoint: mountpoint,
			Fstype:     fstype,
			Total:      total,
			Used:       used,
			Available:  avail,
		}
		if total > 0 {
			du.UsagePercent = float64(used) / float64(total) * 100
		}
		seen[mountpoint] = true
		out = append(out, du)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("scan mounts: %w", err)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Mountpoint < out[j].Mountpoint })
	return out, nil
}

func (c *Collector) readDiskstats() (map[string]counters, error) {
	path := filepath.Join(c.procRoot, "diskstats")
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	out := map[string]counters{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 10 {
			continue
		}
		name := fields[2]
		if skipDevice(name) {
			continue
		}
		rdOps, err1 := strconv.ParseUint(fields[3], 10, 64)
		rdSectors, err2 := strconv.ParseUint(fields[5], 10, 64)
		wrOps, err3 := strconv.ParseUint(fields[7], 10, 64)
		wrSectors, err4 := strconv.ParseUint(fields[9], 10, 64)
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
			continue
		}
		out[name] = counters{sectorsRead: rdSectors, sectorsWrite: wrSectors, readOps: rdOps, writeOps: wrOps}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("scan diskstats: %w", err)
	}
	// Drop partition entries when their whole-disk device is also present, to
	// avoid double-counting IO in aggregate throughput.
	for name := range out {
		if isPartitionOf(name, out) {
			delete(out, name)
		}
	}
	return out, nil
}

func isPartitionOf(name string, all map[string]counters) bool {
	for other := range all {
		if other == name || len(other) >= len(name) || !strings.HasPrefix(name, other) {
			continue
		}
		suffix := name[len(other):]
		if allDigits(suffix) || (len(suffix) > 1 && suffix[0] == 'p' && allDigits(suffix[1:])) {
			return true
		}
	}
	return false
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func unescape(s string) string {
	// /proc/mounts encodes spaces as \040, tabs as \011, etc.
	replacer := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	return replacer.Replace(s)
}
