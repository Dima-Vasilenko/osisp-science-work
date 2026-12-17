// Package cgroups implements safe management of a dedicated cgroups v2 test
// group. It never touches arbitrary system groups: only directories prefixed
// with the configured test prefix directly under the cgroup root are managed.
package cgroups

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"linux-resource-monitor/internal/domain"
)

var validSuffix = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,31}$`)

type groupState struct {
	pids          map[int]struct{}
	prevUsageUsec uint64
	prevAt        time.Time
	expectedCPU   string
	expectedMem   string
}

type Manager struct {
	root   string
	prefix string
	now    func() time.Time

	mu          sync.Mutex
	groups      map[string]*groupState
	canManage   bool
	reason      string
	controllers []string
}

func New(root, prefix string) *Manager {
	if prefix == "" {
		prefix = "lrm-test-"
	}
	m := &Manager{
		root:   root,
		prefix: prefix,
		now:    time.Now,
		groups: map[string]*groupState{},
	}
	m.detect()
	return m
}

func (m *Manager) detect() {
	controllersPath := filepath.Join(m.root, "cgroup.controllers")
	if _, err := os.Stat(controllersPath); err != nil {
		m.canManage = false
		m.reason = "cgroups v2 controllers file not found (cgroups v2 may be unavailable)"
		return
	}
	if data, err := os.ReadFile(controllersPath); err == nil {
		m.controllers = strings.Fields(string(data))
	}
	if err := syscall.Access(m.root, 2 /* W_OK */); err != nil {
		m.canManage = false
		m.reason = fmt.Sprintf("no write access to %s: %v (run with sufficient privileges or delegate a cgroup subtree)", m.root, err)
		return
	}
	m.canManage = true
}

func (m *Manager) Status() domain.CgroupStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return domain.CgroupStatus{
		Enabled:         fileExists(filepath.Join(m.root, "cgroup.controllers")),
		Version:         2,
		Mountpoint:      m.root,
		Controllers:     append([]string{}, m.controllers...),
		CurrentCgroup:   currentCgroup(),
		CanManage:       m.canManage,
		Reason:          m.reason,
		TestGroupPrefix: m.prefix,
	}
}

func (m *Manager) hasController(name string) bool {
	for _, c := range m.controllers {
		if c == name {
			return true
		}
	}
	return false
}

func (m *Manager) fullName(suffix string) (string, error) {
	if !validSuffix.MatchString(suffix) {
		return "", fmt.Errorf("invalid group name %q: use 1-32 chars [a-zA-Z0-9_-]", suffix)
	}
	return m.prefix + suffix, nil
}

func (m *Manager) ensureManageable() error {
	if !m.canManage {
		if m.reason == "" {
			return errors.New("cgroup management is not permitted in this environment")
		}
		return errors.New(m.reason)
	}
	return nil
}

// Create makes a new test group and enables the cpu and memory controllers for
// its subtree.
func (m *Manager) Create(suffix string) (string, error) {
	if err := m.ensureManageable(); err != nil {
		return "", err
	}
	name, err := m.fullName(suffix)
	if err != nil {
		return "", err
	}
	path := filepath.Join(m.root, name)
	if _, err := os.Stat(path); err == nil {
		return "", fmt.Errorf("cgroup %s already exists", name)
	}
	if !m.hasController("cpu") || !m.hasController("memory") {
		return "", fmt.Errorf("required controllers not available: controllers=%v", m.controllers)
	}
	// Enable controllers in the parent subtree so children can use them.
	if err := m.enableControllers("cpu", "memory"); err != nil {
		return "", err
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		return "", fmt.Errorf("create cgroup %s: %w", name, err)
	}
	m.mu.Lock()
	m.groups[suffix] = &groupState{pids: map[int]struct{}{}, prevAt: m.now()}
	m.mu.Unlock()
	return name, nil
}

func (m *Manager) enableControllers(names ...string) error {
	ctrlPath := filepath.Join(m.root, "cgroup.subtree_control")
	data, err := os.ReadFile(ctrlPath)
	if err != nil {
		return fmt.Errorf("read %s: %w", ctrlPath, err)
	}
	enabled := map[string]bool{}
	for _, c := range strings.Fields(string(data)) {
		enabled[c] = true
	}
	var toAdd []string
	for _, n := range names {
		if !enabled[n] {
			toAdd = append(toAdd, "+"+n)
		}
	}
	if len(toAdd) == 0 {
		return nil
	}
	if err := os.WriteFile(ctrlPath, []byte(strings.Join(toAdd, " ")), 0o644); err != nil {
		return fmt.Errorf("enable controllers %v: %w (requires write access to parent cgroup subtree)", toAdd, err)
	}
	return nil
}

// SetCPULimit writes cpu.max "<quota> <period>" for a percentage of one CPU.
func (m *Manager) SetCPULimit(suffix string, percent float64) error {
	if err := m.ensureManageable(); err != nil {
		return err
	}
	if percent <= 0 || percent > 10000 {
		return fmt.Errorf("cpu limit percent must be in (0, 10000]")
	}
	name, err := m.fullName(suffix)
	if err != nil {
		return err
	}
	path, err := m.groupPath(suffix)
	if err != nil {
		return err
	}
	period := 100000
	quota := int(percent / 100 * float64(period))
	if quota < 1000 {
		quota = 1000
	}
	value := fmt.Sprintf("%d %d", quota, period)
	if err := os.WriteFile(filepath.Join(path, "cpu.max"), []byte(value), 0o644); err != nil {
		return fmt.Errorf("write cpu.max for %s: %w", name, err)
	}
	// Verify by reading back.
	got, err := readTrimmed(filepath.Join(path, "cpu.max"))
	if err != nil {
		return fmt.Errorf("verify cpu.max: %w", err)
	}
	if got != value {
		return fmt.Errorf("cpu.max verification failed: wrote %q, read %q", value, got)
	}
	m.mu.Lock()
	if st := m.groups[suffix]; st != nil {
		st.expectedCPU = value
	}
	m.mu.Unlock()
	return nil
}

// SetMemoryLimit writes memory.max (bytes) or "max".
func (m *Manager) SetMemoryLimit(suffix string, bytes uint64) error {
	if err := m.ensureManageable(); err != nil {
		return err
	}
	name, err := m.fullName(suffix)
	if err != nil {
		return err
	}
	path, err := m.groupPath(suffix)
	if err != nil {
		return err
	}
	value := "max"
	if bytes > 0 {
		if bytes < 4*1024*1024 {
			return fmt.Errorf("memory limit must be at least 4 MiB or 0 for unlimited")
		}
		value = strconv.FormatUint(bytes, 10)
	}
	if err := os.WriteFile(filepath.Join(path, "memory.max"), []byte(value), 0o644); err != nil {
		return fmt.Errorf("write memory.max for %s: %w", name, err)
	}
	got, err := readTrimmed(filepath.Join(path, "memory.max"))
	if err != nil {
		return fmt.Errorf("verify memory.max: %w", err)
	}
	if got != value {
		return fmt.Errorf("memory.max verification failed: wrote %q, read %q", value, got)
	}
	m.mu.Lock()
	if st := m.groups[suffix]; st != nil {
		st.expectedMem = value
	}
	m.mu.Unlock()
	return nil
}

// AddPID moves a process into the test group.
func (m *Manager) AddPID(suffix string, pid int) error {
	if err := m.ensureManageable(); err != nil {
		return err
	}
	if pid <= 0 {
		return fmt.Errorf("invalid pid %d", pid)
	}
	if pid == 1 || pid == 2 || pid == os.Getpid() {
		return fmt.Errorf("refusing to move critical process %d into test cgroup", pid)
	}
	path, err := m.groupPath(suffix)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join("/proc", strconv.Itoa(pid))); err != nil {
		return fmt.Errorf("process %d does not exist", pid)
	}
	if err := os.WriteFile(filepath.Join(path, "cgroup.procs"), []byte(strconv.Itoa(pid)), 0o644); err != nil {
		return fmt.Errorf("add pid %d to cgroup: %w", pid, err)
	}
	m.mu.Lock()
	if st := m.groups[suffix]; st != nil {
		st.pids[pid] = struct{}{}
	}
	m.mu.Unlock()
	return nil
}

// Stats reads actual usage and applied limits from the group's files.
func (m *Manager) Stats(suffix string) (domain.CgroupStats, error) {
	name, err := m.fullName(suffix)
	if err != nil {
		return domain.CgroupStats{}, err
	}
	path, err := m.groupPath(suffix)
	if err != nil {
		return domain.CgroupStats{}, err
	}
	st := domain.CgroupStats{Name: name, Path: path}
	if v, err := readTrimmed(filepath.Join(path, "cpu.max")); err == nil {
		st.CPUMax = v
	}
	if v, err := readTrimmed(filepath.Join(path, "memory.max")); err == nil {
		st.MemoryMax = v
	}
	if v, err := readUint(filepath.Join(path, "memory.current")); err == nil {
		st.MemoryCurrent = v
	}
	usageUsec, _ := parseCPUStat(filepath.Join(path, "cpu.stat"))
	st.CPUStatUsageUsec = usageUsec
	if pids, err := readPIDs(filepath.Join(path, "cgroup.procs")); err == nil {
		st.PIDs = pids
	}

	m.mu.Lock()
	gs := m.groups[suffix]
	if gs == nil {
		gs = &groupState{pids: map[int]struct{}{}, prevAt: m.now()}
		m.groups[suffix] = gs
	}
	now := m.now()
	if gs.prevUsageUsec > 0 && usageUsec >= gs.prevUsageUsec {
		dt := now.Sub(gs.prevAt).Seconds()
		if dt > 0 {
			st.CPUUsagePercent = float64(usageUsec-gs.prevUsageUsec) / (dt * 1e6) * 100
		}
	}
	gs.prevUsageUsec = usageUsec
	gs.prevAt = now
	expectedCPU, expectedMem := gs.expectedCPU, gs.expectedMem
	m.mu.Unlock()

	st.Applied = (expectedCPU == "" || expectedCPU == st.CPUMax) && (expectedMem == "" || expectedMem == st.MemoryMax)
	if !st.Applied {
		st.VerifiedNote = fmt.Sprintf("limit mismatch: expected cpu.max=%q memory.max=%q, found cpu.max=%q memory.max=%q", expectedCPU, expectedMem, st.CPUMax, st.MemoryMax)
	}
	return st, nil
}

// Delete removes a test group. Managed PIDs are moved back to the root cgroup
// first; the directory is removed only when empty.
func (m *Manager) Delete(suffix string) error {
	if err := m.ensureManageable(); err != nil {
		return err
	}
	name, err := m.fullName(suffix)
	if err != nil {
		return err
	}
	path, err := m.groupPath(suffix)
	if err != nil {
		return err
	}
	pids, err := readPIDs(filepath.Join(path, "cgroup.procs"))
	if err != nil {
		return fmt.Errorf("read cgroup.procs: %w", err)
	}
	if len(pids) > 0 {
		m.mu.Lock()
		gs := m.groups[suffix]
		m.mu.Unlock()
		for _, pid := range pids {
			if gs != nil {
				if _, ok := gs.pids[pid]; !ok {
					return fmt.Errorf("refusing to delete %s: it contains foreign pid %d not added by this application", name, pid)
				}
			}
			if err := os.WriteFile(filepath.Join(m.root, "cgroup.procs"), []byte(strconv.Itoa(pid)), 0o644); err != nil {
				return fmt.Errorf("move pid %d out of %s: %w", pid, name, err)
			}
		}
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("remove cgroup %s: %w", name, err)
	}
	m.mu.Lock()
	delete(m.groups, suffix)
	m.mu.Unlock()
	return nil
}

func (m *Manager) groupPath(suffix string) (string, error) {
	name, err := m.fullName(suffix)
	if err != nil {
		return "", err
	}
	path := filepath.Join(m.root, name)
	if _, err := os.Stat(path); err != nil {
		return "", fmt.Errorf("cgroup %s does not exist", name)
	}
	return path, nil
}

func readTrimmed(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

func readUint(path string) (uint64, error) {
	s, err := readTrimmed(path)
	if err != nil {
		return 0, err
	}
	return strconv.ParseUint(s, 10, 64)
}

func parseCPUStat(path string) (uint64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "usage_usec" {
			return strconv.ParseUint(fields[1], 10, 64)
		}
	}
	return 0, errors.New("usage_usec not found")
}

func readPIDs(path string) ([]int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []int
	for _, f := range strings.Fields(string(data)) {
		if v, err := strconv.Atoi(f); err == nil {
			out = append(out, v)
		}
	}
	return out, nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func currentCgroup() string {
	data, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "0::") {
			return strings.TrimPrefix(line, "0::")
		}
	}
	return ""
}
