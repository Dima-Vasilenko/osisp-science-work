// Package processmgr implements safe, validated process control operations:
// reading and changing nice priority and sending a limited set of signals.
package processmgr

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
)

// protectedNames are processes that must never be signalled or reprioritised by
// this prototype.
var protectedNames = map[string]bool{
	"systemd": true, "init": true, "kthreadd": true, "kworker": true,
	"kthread": true, "migration": true, "watchdog": true, "rcu_sched": true,
}

// allowedSignals maps API signal names to signals.
var allowedSignals = map[string]syscall.Signal{
	"SIGTERM": syscall.SIGTERM,
	"SIGINT":  syscall.SIGINT,
	"SIGHUP":  syscall.SIGHUP,
	"SIGKILL": syscall.SIGKILL,
	"SIGSTOP": syscall.SIGSTOP,
	"SIGCONT": syscall.SIGCONT,
	"SIGUSR1": syscall.SIGUSR1,
	"SIGUSR2": syscall.SIGUSR2,
}

type Manager struct {
	procRoot string
}

func New(procRoot string) *Manager { return &Manager{procRoot: procRoot} }

type ProcessIdentity struct {
	PID  int
	Name string
	UID  int
}

func (m *Manager) identity(pid int) (ProcessIdentity, error) {
	if pid <= 0 {
		return ProcessIdentity{}, fmt.Errorf("invalid pid %d", pid)
	}
	base := filepath.Join(m.procRoot, strconv.Itoa(pid))
	if _, err := os.Stat(base); err != nil {
		return ProcessIdentity{}, fmt.Errorf("process %d does not exist", pid)
	}
	name, err := os.ReadFile(filepath.Join(base, "comm"))
	if err != nil {
		return ProcessIdentity{}, fmt.Errorf("process %d is not readable: %w", pid, err)
	}
	return ProcessIdentity{PID: pid, Name: trimNL(string(name)), UID: readUID(base)}, nil
}

// validate rejects operations on critical or self processes.
func (m *Manager) validate(pid int) (ProcessIdentity, error) {
	id, err := m.identity(pid)
	if err != nil {
		return id, err
	}
	if pid <= 2 {
		return id, fmt.Errorf("refusing to manage critical system process %d (%s)", pid, id.Name)
	}
	if pid == os.Getpid() || pid == os.Getppid() {
		return id, fmt.Errorf("refusing to manage the monitor itself (pid %d)", pid)
	}
	if protectedNames[id.Name] {
		return id, fmt.Errorf("refusing to manage protected kernel/system process %s", id.Name)
	}
	return id, nil
}

// GetPriority returns the current nice value of a process.
func (m *Manager) GetPriority(pid int) (int, error) {
	id, err := m.identity(pid)
	if err != nil {
		return 0, err
	}
	raw, err := syscall.Getpriority(syscall.PRIO_PROCESS, id.PID)
	if err != nil {
		return 0, fmt.Errorf("getpriority(%d): %w", pid, err)
	}
	// The raw getpriority(2) syscall returns 20-nice (so that -1 can signal an
	// error). Convert back to the nice value.
	return 20 - raw, nil
}

// SetPriority changes the nice value after validation.
func (m *Manager) SetPriority(pid, nice int) (int, error) {
	if nice < -20 || nice > 19 {
		return 0, fmt.Errorf("nice value %d out of range [-20, 19]", nice)
	}
	id, err := m.validate(pid)
	if err != nil {
		return 0, err
	}
	if id.UID != os.Getuid() && os.Geteuid() != 0 {
		return 0, fmt.Errorf("permission denied: process %d is owned by uid %d, current uid %d", pid, id.UID, os.Getuid())
	}
	if err := syscall.Setpriority(syscall.PRIO_PROCESS, id.PID, nice); err != nil {
		return 0, fmt.Errorf("setpriority(%d, %d): %w", pid, nice, err)
	}
	// Verify the change actually took effect.
	raw, err := syscall.Getpriority(syscall.PRIO_PROCESS, id.PID)
	if err != nil {
		return 0, fmt.Errorf("verify priority: %w", err)
	}
	got := 20 - raw
	if got != nice {
		return got, fmt.Errorf("priority verification failed: requested %d, got %d", nice, got)
	}
	return got, nil
}

// Signal sends an allow-listed signal after validation.
func (m *Manager) Signal(pid int, sigName string) error {
	sig, ok := allowedSignals[sigName]
	if !ok {
		return fmt.Errorf("signal %q is not allowed", sigName)
	}
	id, err := m.validate(pid)
	if err != nil {
		return err
	}
	if id.UID != os.Getuid() && os.Geteuid() != 0 {
		return fmt.Errorf("permission denied: process %d is owned by uid %d, current uid %d", pid, id.UID, os.Getuid())
	}
	if err := syscall.Kill(id.PID, sig); err != nil {
		return fmt.Errorf("kill(%d, %s): %w", pid, sigName, err)
	}
	return nil
}

func readUID(procDir string) int {
	data, err := os.ReadFile(filepath.Join(procDir, "status"))
	if err != nil {
		return -1
	}
	for _, line := range splitLines(data) {
		if len(line) > 4 && line[:4] == "Uid:" {
			fields := fieldsWS(line)
			if len(fields) >= 2 {
				if v, err := strconv.Atoi(fields[1]); err == nil {
					return v
				}
			}
		}
	}
	return -1
}

func trimNL(s string) string {
	for len(s) > 0 && (s[len(s)-1] == '\n' || s[len(s)-1] == '\r') {
		s = s[:len(s)-1]
	}
	return s
}

func splitLines(b []byte) []string {
	var out []string
	start := 0
	for i := 0; i < len(b); i++ {
		if b[i] == '\n' {
			out = append(out, string(b[start:i]))
			start = i + 1
		}
	}
	if start < len(b) {
		out = append(out, string(b[start:]))
	}
	return out
}

func fieldsWS(s string) []string {
	var out []string
	inField := false
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			if inField {
				out = append(out, s[start:i])
				inField = false
			}
		} else if !inField {
			inField = true
			start = i
		}
	}
	if inField {
		out = append(out, s[start:])
	}
	return out
}
