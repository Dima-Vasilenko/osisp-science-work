// Package sysinfo gathers mostly-static host information.
package sysinfo

import (
	"bufio"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"linux-resource-monitor/internal/domain"
)

const Version = "0.1.0-research"

type Provider struct {
	procRoot string
	sysRoot  string
}

func New(procRoot, sysRoot string) *Provider {
	return &Provider{procRoot: procRoot, sysRoot: sysRoot}
}

func (p *Provider) Info() domain.SystemInfo {
	host, _ := os.Hostname()
	info := domain.SystemInfo{
		Hostname:     host,
		OS:           osRelease(),
		Kernel:       readTrim(filepath.Join(p.procRoot, "sys/kernel/osrelease")),
		Architecture: runtime.GOARCH,
		LogicalCores: runtime.NumCPU(),
		AppVersion:   Version,
		GoVersion:    runtime.Version(),
	}
	if info.Kernel == "" {
		info.Kernel = readTrim(filepath.Join(p.procRoot, "version"))
	}
	if up, err := readFloat(filepath.Join(p.procRoot, "uptime")); err == nil {
		info.UptimeSeconds = up
		info.BootTime = time.Now().Add(-time.Duration(up * float64(time.Second)))
	}
	if total, err := readMemTotal(filepath.Join(p.procRoot, "meminfo")); err == nil {
		info.TotalMemory = total
	}
	return info
}

func osRelease() string {
	f, err := os.Open("/etc/os-release")
	if err != nil {
		return runtime.GOOS
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if strings.HasPrefix(sc.Text(), "PRETTY_NAME=") {
			v := strings.TrimPrefix(sc.Text(), "PRETTY_NAME=")
			return strings.Trim(v, `"`)
		}
	}
	return runtime.GOOS
}

func readTrim(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func readFloat(path string) (float64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	fields := strings.Fields(string(data))
	return strconv.ParseFloat(fields[0], 64)
}

func readMemTotal(path string) (uint64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "MemTotal:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				v, err := strconv.ParseUint(fields[1], 10, 64)
				return v * 1024, err
			}
		}
	}
	return 0, os.ErrNotExist
}
