// Package ebpf loads the CO-RE eBPF object built from ebpf/src/proc_events.bpf.c
// using the pure-Go cilium/ebpf loader, attaches the process lifecycle raw
// tracepoints and streams ring-buffer events to the backend.
package ebpf

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/cilium/ebpf"
	"github.com/cilium/ebpf/link"
	"github.com/cilium/ebpf/ringbuf"

	"linux-resource-monitor/internal/domain"
)

type rawEvent struct {
	PID      uint32
	PPID     uint32
	TGID     uint32
	Type     uint32
	ExitCode int32
	Reserved uint32
	TSNs     uint64
	Comm     [16]byte
}

var tracepoints = []struct{ prog, tp string }{
	{"handle_exec", "sched_process_exec"},
	{"handle_fork", "sched_process_fork"},
	{"handle_exit", "sched_process_exit"},
}

type Collector struct {
	objectPath string
	events     chan domain.SystemEvent

	mu      sync.RWMutex
	status  domain.EBPFStatus
	running bool

	coll   *ebpf.Collection
	reader *ringbuf.Reader
	links  []link.Link
	lost   *ebpf.Map

	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func New(objectPath string) *Collector {
	return &Collector{
		objectPath: objectPath,
		events:     make(chan domain.SystemEvent, 2048),
		status: domain.EBPFStatus{
			Tracepoints: []string{"sched_process_exec", "sched_process_fork", "sched_process_exit"},
		},
	}
}

func (c *Collector) Events() <-chan domain.SystemEvent { return c.events }

func (c *Collector) Status() domain.EBPFStatus {
	c.mu.RLock()
	defer c.mu.RUnlock()
	st := c.status
	st.Tracepoints = append([]string{}, c.status.Tracepoints...)
	return st
}

func (c *Collector) kernelVersion() string {
	data, err := os.ReadFile("/proc/sys/kernel/osrelease")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func btfAvailable() bool {
	_, err := os.Stat("/sys/kernel/btf/vmlinux")
	return err == nil
}

// prereqError returns a human-readable reason when eBPF cannot be used, or nil.
func (c *Collector) prereqError() error {
	if _, err := os.Stat(c.objectPath); err != nil {
		return fmt.Errorf("eBPF object %q not found (build it with `make ebpf`): %v", c.objectPath, err)
	}
	if !btfAvailable() {
		return errors.New("kernel BTF is not available at /sys/kernel/btf/vmlinux; CO-RE cannot load the object")
	}
	if os.Geteuid() != 0 {
		if data, err := os.ReadFile("/proc/sys/kernel/unprivileged_bpf_disabled"); err == nil {
			v := strings.TrimSpace(string(data))
			if v != "0" {
				return fmt.Errorf("eBPF requires root/CAP_BPF: running as uid %d and unprivileged_bpf_disabled=%s (set 2 means disabled permanently)", os.Geteuid(), v)
			}
		}
	}
	return nil
}

// Start loads and attaches the eBPF programs. On failure the status is updated
// with the exact reason and the error is returned.
func (c *Collector) Start(ctx context.Context) error {
	c.mu.Lock()
	if c.running {
		c.mu.Unlock()
		return errors.New("eBPF collector already running")
	}
	c.status.KernelVersion = c.kernelVersion()
	c.status.BTFAvailable = btfAvailable()
	c.mu.Unlock()

	if err := c.prereqError(); err != nil {
		c.setUnavailable(err)
		return err
	}

	spec, err := ebpf.LoadCollectionSpec(c.objectPath)
	if err != nil {
		err = fmt.Errorf("load eBPF object spec: %w", err)
		c.setUnavailable(err)
		return err
	}
	coll, err := ebpf.NewCollection(spec)
	if err != nil {
		err = fmt.Errorf("load eBPF programs into kernel: %w", err)
		c.setUnavailable(err)
		return err
	}

	links := make([]link.Link, 0, len(tracepoints))
	for _, t := range tracepoints {
		prog := coll.Programs[t.prog]
		if prog == nil {
			cleanupCollection(coll, links, nil)
			err = fmt.Errorf("program %q not found in object", t.prog)
			c.setUnavailable(err)
			return err
		}
		l, err := link.AttachRawTracepoint(link.RawTracepointOptions{Name: t.tp, Program: prog})
		if err != nil {
			cleanupCollection(coll, links, nil)
			err = fmt.Errorf("attach raw tracepoint %s: %w (kernel may lack this tracepoint or permissions)", t.tp, err)
			c.setUnavailable(err)
			return err
		}
		links = append(links, l)
	}

	m := coll.Maps["events"]
	if m == nil {
		cleanupCollection(coll, links, nil)
		err = errors.New("ring buffer map \"events\" not found in object")
		c.setUnavailable(err)
		return err
	}
	rd, err := ringbuf.NewReader(m)
	if err != nil {
		cleanupCollection(coll, links, nil)
		err = fmt.Errorf("create ring buffer reader: %w", err)
		c.setUnavailable(err)
		return err
	}

	ctx, cancel := context.WithCancel(ctx)
	c.mu.Lock()
	c.coll = coll
	c.reader = rd
	c.links = links
	c.lost = coll.Maps["lost_events"]
	c.cancel = cancel
	c.running = true
	c.status.Available = true
	c.status.Enabled = true
	c.status.Reason = ""
	c.status.StartedAt = time.Now()
	c.mu.Unlock()

	c.wg.Add(2)
	go c.pollLoop(ctx)
	go c.lostLoop(ctx)
	return nil
}

func cleanupCollection(coll *ebpf.Collection, links []link.Link, rd *ringbuf.Reader) {
	if rd != nil {
		rd.Close()
	}
	for _, l := range links {
		l.Close()
	}
	if coll != nil {
		coll.Close()
	}
}

func (c *Collector) setUnavailable(err error) {
	c.mu.Lock()
	c.status.Available = false
	c.status.Enabled = false
	c.status.Reason = err.Error()
	c.mu.Unlock()
}

func (c *Collector) pollLoop(ctx context.Context) {
	defer c.wg.Done()
	for {
		record, err := c.reader.Read()
		if err != nil {
			if errors.Is(err, ringbuf.ErrClosed) || ctx.Err() != nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			default:
			}
			// Transient error; brief backoff.
			time.Sleep(50 * time.Millisecond)
			continue
		}
		if len(record.RawSample) < 48 {
			continue
		}
		var raw rawEvent
		if err := binary.Read(strings.NewReader(string(record.RawSample)), binary.LittleEndian, &raw); err != nil {
			continue
		}
		ev := domain.SystemEvent{
			Timestamp: time.Unix(0, int64(raw.TSNs)),
			PID:       int(raw.PID),
			PPID:      int(raw.PPID),
			TGID:      int(raw.TGID),
			Comm:      trimComm(raw.Comm[:]),
			ExitCode:  int(raw.ExitCode),
		}
		switch raw.Type {
		case 0:
			ev.Type = domain.EventExec
		case 1:
			ev.Type = domain.EventFork
		case 2:
			ev.Type = domain.EventExit
		default:
			continue
		}
		c.mu.Lock()
		c.status.EventsTotal++
		c.mu.Unlock()
		select {
		case c.events <- ev:
		case <-ctx.Done():
			return
		}
	}
}

func (c *Collector) lostLoop(ctx context.Context) {
	defer c.wg.Done()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.sampleLost()
		}
	}
}

func (c *Collector) sampleLost() {
	c.mu.RLock()
	m := c.lost
	c.mu.RUnlock()
	if m == nil {
		return
	}
	n, err := ebpf.PossibleCPU()
	if err != nil || n <= 0 {
		return
	}
	vals := make([]uint64, n)
	if err := m.Lookup(uint32(0), &vals); err != nil {
		return
	}
	var total uint64
	for _, v := range vals {
		total += v
	}
	c.mu.Lock()
	c.status.LostEvents = total
	c.mu.Unlock()
}

func (c *Collector) Stop() {
	c.mu.Lock()
	if !c.running {
		c.mu.Unlock()
		return
	}
	c.running = false
	c.status.Enabled = false
	cancel := c.cancel
	rd := c.reader
	links := c.links
	coll := c.coll
	c.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if rd != nil {
		rd.Close()
	}
	c.wg.Wait()
	for _, l := range links {
		l.Close()
	}
	if coll != nil {
		coll.Close()
	}
	close(c.events)
}

func trimComm(b []byte) string {
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return string(b)
}
