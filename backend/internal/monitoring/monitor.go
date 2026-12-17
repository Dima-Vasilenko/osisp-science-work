// Package monitoring composes the individual system collectors into a single
// snapshot provider.
package monitoring

import (
	"fmt"
	"time"

	"linux-resource-monitor/internal/domain"
	"linux-resource-monitor/internal/monitoring/cpu"
	"linux-resource-monitor/internal/monitoring/disk"
	"linux-resource-monitor/internal/monitoring/memory"
	"linux-resource-monitor/internal/monitoring/network"
)

type Monitor struct {
	cpu  *cpu.Collector
	mem  *memory.Collector
	disk *disk.Collector
	net  *network.Collector
	now  func() time.Time
}

func New(procRoot, sysRoot string) *Monitor {
	return &Monitor{
		cpu:  cpu.New(procRoot, sysRoot),
		mem:  memory.New(procRoot),
		disk: disk.New(procRoot),
		net:  network.New(procRoot),
		now:  time.Now,
	}
}

// Sample collects all subsystems. Individual failures are reported so the
// caller can surface partial data without dropping the entire snapshot.
func (m *Monitor) Sample() (domain.SystemSnapshot, error) {
	snap := domain.SystemSnapshot{Timestamp: m.now()}
	var errs []error

	if v, err := m.cpu.Sample(); err != nil {
		errs = append(errs, fmt.Errorf("cpu: %w", err))
	} else {
		snap.CPU = v
	}
	if v, err := m.mem.Sample(); err != nil {
		errs = append(errs, fmt.Errorf("memory: %w", err))
	} else {
		snap.Memory = v
	}
	if v, err := m.disk.Sample(); err != nil {
		errs = append(errs, fmt.Errorf("disk: %w", err))
	} else {
		snap.Disk = v
	}
	if v, err := m.net.Sample(); err != nil {
		errs = append(errs, fmt.Errorf("network: %w", err))
	} else {
		snap.Network = v
	}

	if len(errs) > 0 {
		return snap, joinErrs(errs)
	}
	return snap, nil
}

type multiError []error

func (m multiError) Error() string {
	s := ""
	for i, e := range m {
		if i > 0 {
			s += "; "
		}
		s += e.Error()
	}
	return s
}

func joinErrs(errs []error) error { return multiError(errs) }
