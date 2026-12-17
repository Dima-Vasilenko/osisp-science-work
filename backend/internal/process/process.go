// Package process collects per-process information from /proc/<pid>/.
package process

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"linux-resource-monitor/internal/domain"
)

// userHZ is the Linux USER_HZ value used to convert jiffies to seconds. On all
// supported Linux architectures (x86_64, arm64, ...) it is 100. It is exposed so
// tests can override it.
var userHZ = 100.0

type prevCPU struct {
	ticks uint64
	at    time.Time
}

type Collector struct {
	procRoot string
	now      func() time.Time
	pageSize uint64

	mu    sync.Mutex
	prev  map[int]prevCPU
	users map[string]string

	workers int
}

func New(procRoot string) *Collector {
	c := &Collector{
		procRoot: procRoot,
		now:      time.Now,
		pageSize: uint64(os.Getpagesize()),
		prev:     map[int]prevCPU{},
		users:    loadUsers("/etc/passwd"),
		workers:  8,
	}
	c.seedBaseline()
	return c
}

// seedBaseline records the current CPU tick counters so the first Sample can
// compute a current (interval-based) utilisation rather than lifetime averages.
func (c *Collector) seedBaseline() {
	entries, err := os.ReadDir(c.procRoot)
	if err != nil {
		return
	}
	now := c.now()
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		st, err := readStat(filepath.Join(c.procRoot, e.Name(), "stat"))
		if err != nil {
			continue
		}
		c.prev[pid] = prevCPU{ticks: st.utime + st.stime, at: now}
	}
}

// Sample returns the current process list. memTotal is used to compute each
// process's share of RAM. Processes that disappear mid-scan are skipped.
func (c *Collector) Sample(memTotal uint64) ([]domain.ProcessInfo, error) {
	entries, err := os.ReadDir(c.procRoot)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", c.procRoot, err)
	}
	now := c.now()

	type job struct{ pid int }
	jobs := make(chan job)
	results := make(chan domain.ProcessInfo, 256)

	var wg sync.WaitGroup
	workers := c.workers
	if workers < 1 {
		workers = 1
	}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				if info, ok := c.collectOne(j.pid, now, memTotal); ok {
					results <- info
				}
			}
		}()
	}

	go func() {
		for _, e := range entries {
			pid, err := strconv.Atoi(e.Name())
			if err != nil {
				continue
			}
			jobs <- job{pid: pid}
		}
		close(jobs)
		wg.Wait()
		close(results)
	}()

	procs := make([]domain.ProcessInfo, 0, 256)
	seen := make(map[int]struct{}, 256)
	for p := range results {
		procs = append(procs, p)
		seen[p.PID] = struct{}{}
	}

	c.mu.Lock()
	for pid := range c.prev {
		if _, ok := seen[pid]; !ok {
			delete(c.prev, pid)
		}
	}
	c.mu.Unlock()

	return procs, nil
}

func (c *Collector) collectOne(pid int, now time.Time, memTotal uint64) (domain.ProcessInfo, bool) {
	base := filepath.Join(c.procRoot, strconv.Itoa(pid))
	st, err := readStat(filepath.Join(base, "stat"))
	if err != nil {
		return domain.ProcessInfo{}, false
	}

	info := domain.ProcessInfo{
		PID:        pid,
		PPID:       st.ppid,
		Name:       st.comm,
		State:      st.state,
		VSZ:        st.vsize,
		RSS:        st.rssPages * c.pageSize,
		NumThreads: st.numThreads,
		Priority:   st.nice,
		StartTime:  now,
	}

	// Process start time: boot time + starttime jiffies. age = uptime - startJiffies.
	if up, err := readUptime(filepath.Join(c.procRoot, "uptime")); err == nil {
		age := up - float64(st.startTicks)/userHZ
		if age < 0 {
			age = 0
		}
		info.UptimeSeconds = age
		info.StartTime = now.Add(-time.Duration(age * float64(time.Second)))
	}

	if st.uid >= 0 {
		if name, ok := c.users[strconv.Itoa(st.uid)]; ok {
			info.User = name
		} else {
			info.User = strconv.Itoa(st.uid)
		}
	}

	if memTotal > 0 {
		info.MemoryPercent = float64(info.RSS) / float64(memTotal) * 100
	}

	// CPU usage from the delta of cumulative jiffies.
	ticks := st.utime + st.stime
	c.mu.Lock()
	prev, had := c.prev[pid]
	c.prev[pid] = prevCPU{ticks: ticks, at: now}
	c.mu.Unlock()
	if had {
		dt := now.Sub(prev.at).Seconds()
		if dt > 0 && ticks >= prev.ticks {
			info.CPUPercent = float64(ticks-prev.ticks) / (dt * userHZ) * 100
		}
	}

	if rb, wb, rerr, werr := readIO(base); rerr == nil || werr == nil {
		info.ReadBytes = rb
		info.WriteBytes = wb
		_ = rerr
		_ = werr
	}

	if cmd, ok := readCmdline(base); ok {
		info.Cmdline = cmd
		info.CmdlineAvailable = true
	}
	return info, true
}

type statData struct {
	comm       string
	state      string
	ppid       int
	utime      uint64
	stime      uint64
	nice       int
	numThreads int
	startTicks uint64
	vsize      uint64
	rssPages   uint64
	uid        int
}

func readStat(path string) (statData, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return statData{}, err
	}
	st, err := parseStat(string(data))
	if err != nil {
		return st, err
	}
	st.uid = readUID(filepath.Dir(path))
	return st, nil
}

// parseStat parses /proc/<pid>/stat. The comm field is wrapped in parentheses
// and may itself contain spaces and parentheses, so we locate the last ')'.
func parseStat(s string) (statData, error) {
	open := strings.IndexByte(s, '(')
	closeIdx := strings.LastIndexByte(s, ')')
	if open < 0 || closeIdx < 0 || closeIdx < open {
		return statData{}, errors.New("malformed stat: no comm field")
	}
	comm := s[open+1 : closeIdx]
	rest := strings.Fields(s[closeIdx+1:])
	// rest[0] is field 3 (state). utime is field 14 -> index 11; stime 15 -> 12.
	if len(rest) < 22 {
		return statData{}, fmt.Errorf("malformed stat: only %d trailing fields", len(rest))
	}
	atoi := func(i int) int { v, _ := strconv.Atoi(rest[i]); return v }
	atou := func(i int) uint64 { v, _ := strconv.ParseUint(rest[i], 10, 64); return v }

	return statData{
		comm:       comm,
		state:      rest[0],
		ppid:       atoi(1),
		utime:      atou(11),
		stime:      atou(12),
		nice:       atoi(16),
		numThreads: atoi(17),
		startTicks: atou(19),
		vsize:      atou(20),
		rssPages:   atou(21),
	}, nil
}

func readUID(procDir string) int {
	f, err := os.Open(filepath.Join(procDir, "status"))
	if err != nil {
		return -1
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "Uid:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				uid, err := strconv.Atoi(fields[1])
				if err == nil {
					return uid
				}
			}
		}
	}
	return -1
}

func readIO(procDir string) (read, write uint64, rerr, werr error) {
	data, err := os.ReadFile(filepath.Join(procDir, "io"))
	if err != nil {
		return 0, 0, err, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		v, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch fields[0] {
		case "read_bytes:":
			read = v
		case "write_bytes:":
			write = v
		}
	}
	return read, write, nil, nil
}

func readCmdline(procDir string) (string, bool) {
	data, err := os.ReadFile(filepath.Join(procDir, "cmdline"))
	if err != nil || len(data) == 0 {
		return "", false
	}
	// /proc/<pid>/cmdline uses NUL separators. We intentionally only expose the
	// argv strings (no environment) and truncate to avoid dumping huge commands.
	s := strings.ReplaceAll(string(data), "\x00", " ")
	s = strings.TrimSpace(s)
	if len(s) > 512 {
		s = s[:512] + "..."
	}
	return s, true
}

func readUptime(path string) (float64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0, errors.New("empty uptime")
	}
	return strconv.ParseFloat(fields[0], 64)
}

func loadUsers(path string) map[string]string {
	out := map[string]string{}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		parts := strings.Split(sc.Text(), ":")
		if len(parts) >= 3 {
			out[parts[2]] = parts[0]
		}
	}
	return out
}

// Detail returns extended information for a single process.
func (c *Collector) Detail(pid int, memTotal uint64) (domain.ProcessDetail, error) {
	base := filepath.Join(c.procRoot, strconv.Itoa(pid))
	if _, err := os.Stat(base); err != nil {
		return domain.ProcessDetail{}, fmt.Errorf("process %d not found: %w", pid, err)
	}
	info, ok := c.collectOne(pid, c.now(), memTotal)
	if !ok {
		return domain.ProcessDetail{}, fmt.Errorf("process %d disappeared while reading", pid)
	}
	d := domain.ProcessDetail{ProcessInfo: info}
	if exe, err := os.Readlink(filepath.Join(base, "exe")); err == nil {
		d.Exe = exe
	} else {
		d.Exe = "unavailable: " + err.Error()
	}
	if cwd, err := os.Readlink(filepath.Join(base, "cwd")); err == nil {
		d.WorkingDir = cwd
	} else {
		d.WorkingDir = "unavailable: " + err.Error()
	}
	if v, err := readStatusField(base, "VmRSS:"); err == nil {
		d.RSS = v * 1024
	}
	if v, err := readStatusField(base, "Voluntary_ctxt_switches:"); err == nil {
		d.VoluntaryCtxtSwitches = v
	}
	if v, err := readStatusField(base, "Involuntary_ctxt_switches:"); err == nil {
		d.InvoluntaryCtxtSwitches = v
	}
	if v, err := readStatusField(base, "VmSwap:"); err == nil {
		_ = v
	}
	if _, _, rerr, werr := readIO(base); rerr != nil {
		d.ReadBytesError = rerr.Error()
	} else if werr != nil {
		d.WriteBytesError = werr.Error()
	}
	return d, nil
}

func readStatusField(procDir, key string) (uint64, error) {
	f, err := os.Open(filepath.Join(procDir, "status"))
	if err != nil {
		return 0, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, key) {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				return strconv.ParseUint(fields[1], 10, 64)
			}
		}
	}
	return 0, fmt.Errorf("field %s not found", key)
}
