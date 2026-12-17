// Package engine wires the collectors, analytics, storage, eBPF collector and
// resource managers together and runs the periodic sampling loop.
package engine

import (
	"context"
	"fmt"
	"log"
	"sort"
	"sync"
	"time"

	"linux-resource-monitor/internal/analytics"
	"linux-resource-monitor/internal/config"
	"linux-resource-monitor/internal/domain"
	"linux-resource-monitor/internal/ebpf"
	"linux-resource-monitor/internal/monitoring"
	"linux-resource-monitor/internal/process"
	"linux-resource-monitor/internal/resource/cgroups"
	"linux-resource-monitor/internal/resource/processmgr"
	"linux-resource-monitor/internal/storage"
	"linux-resource-monitor/internal/sysinfo"
)

// Message is broadcast to WebSocket subscribers.
type Message struct {
	Type string      `json:"type"`
	Data interface{} `json:"data"`
}

// SnapshotUpdate is the payload of a "snapshot" WebSocket message.
type SnapshotUpdate struct {
	Snapshot     domain.SystemSnapshot `json:"snapshot"`
	TopProcesses []domain.ProcessInfo  `json:"topProcesses"`
	ProcessCount int                   `json:"processCount"`
	Findings     []domain.Finding      `json:"findings"`
	EBPF         domain.EBPFStatus     `json:"ebpf"`
	Cgroup       domain.CgroupStatus   `json:"cgroup"`
	ServerTime   time.Time             `json:"serverTime"`
}

type Engine struct {
	cfg     config.Config
	monitor *monitoring.Monitor
	proc    *process.Collector
	an      *analytics.Engine
	store   *storage.Store
	ebpf    *ebpf.Collector
	cgroups *cgroups.Manager
	procMgr *processmgr.Manager
	sys     *sysinfo.Provider

	mu          sync.RWMutex
	settings    domain.Settings
	snap        domain.SystemSnapshot
	procs       []domain.ProcessInfo
	findings    []domain.Finding
	lastPersist time.Time
	lastPrune   time.Time

	subMu sync.RWMutex
	subs  map[chan Message]struct{}

	expMu      sync.Mutex
	expRunning bool

	wg       sync.WaitGroup
	stopOnce sync.Once
}

func New(cfg config.Config, store *storage.Store) *Engine {
	e := &Engine{
		cfg:      cfg,
		monitor:  monitoring.New(cfg.ProcRoot, cfg.SysRoot),
		proc:     process.New(cfg.ProcRoot),
		an:       analytics.New(cfg.Analytics),
		store:    store,
		ebpf:     ebpf.New(cfg.EBPFObject),
		cgroups:  cgroups.New(cfg.CgroupRoot, cfg.CgroupTestPrefix),
		procMgr:  processmgr.New(cfg.ProcRoot),
		sys:      sysinfo.New(cfg.ProcRoot, cfg.SysRoot),
		settings: cfg.Settings(),
		subs:     map[chan Message]struct{}{},
	}
	return e
}

func (e *Engine) Start(ctx context.Context) {
	if e.cfg.EBPFEnabled {
		e.wg.Add(1)
		go func() {
			defer e.wg.Done()
			if err := e.ebpf.Start(ctx); err != nil {
				log.Printf("eBPF collector unavailable: %v", err)
				return
			}
			log.Printf("eBPF collector started")
		}()
	} else {
		log.Printf("eBPF collector disabled by configuration")
	}

	e.wg.Add(1)
	go e.loop(ctx)
	e.wg.Add(1)
	go e.eventLoop(ctx)
}

func (e *Engine) Stop() {
	e.stopOnce.Do(func() {
		e.ebpf.Stop()
		e.wg.Wait()
		e.subMu.Lock()
		for ch := range e.subs {
			close(ch)
			delete(e.subs, ch)
		}
		e.subMu.Unlock()
	})
}

func (e *Engine) loop(ctx context.Context) {
	defer e.wg.Done()
	// First measurement immediately, then at the configured interval.
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			e.tick()
			interval := e.currentInterval()
			timer.Reset(interval)
		}
	}
}

func (e *Engine) currentInterval() time.Duration {
	e.mu.RLock()
	ms := e.settings.SampleIntervalMs
	e.mu.RUnlock()
	if ms < 200 {
		ms = 200
	}
	return time.Duration(ms) * time.Millisecond
}

func (e *Engine) tick() {
	snap, err := e.monitor.Sample()
	if err != nil {
		log.Printf("system sample partial: %v", err)
	}
	procs, perr := e.proc.Sample(snap.Memory.Total)
	if perr != nil {
		log.Printf("process sample: %v", perr)
	}
	cores := snap.CPU.LogicalCores
	if cores <= 0 {
		cores = 1
	}
	for i := range procs {
		procs[i].CPUPercentSystem = procs[i].CPUPercent / float64(cores)
	}

	findings := e.an.Update(snap, procs)
	procs, findings = normalizeTickData(&snap, procs, findings)

	e.mu.Lock()
	e.snap = snap
	e.procs = procs
	e.findings = findings
	e.mu.Unlock()

	if e.store != nil {
		for _, f := range findings {
			if id, err := e.store.SaveFinding(f); err == nil {
				f.ID = id
			}
			e.broadcast(Message{Type: "finding", Data: f})
		}
		now := time.Now()
		e.mu.RLock()
		shouldPersist := now.Sub(e.lastPersist) >= e.cfg.PersistenceInterval
		e.mu.RUnlock()
		if shouldPersist {
			if err := e.store.SaveSnapshot(snap); err != nil {
				log.Printf("persist snapshot: %v", err)
			}
			e.mu.Lock()
			e.lastPersist = now
			e.mu.Unlock()
		}
		e.mu.RLock()
		shouldPrune := now.Sub(e.lastPrune) >= time.Minute
		e.mu.RUnlock()
		if shouldPrune {
			if err := e.store.Prune(e.cfg.HistoryRetention, e.cfg.HistoryPointLimit); err != nil {
				log.Printf("prune history: %v", err)
			}
			e.mu.Lock()
			e.lastPrune = now
			e.mu.Unlock()
		}
	}

	update := SnapshotUpdate{
		Snapshot:     snap,
		TopProcesses: topByCPU(procs, 12),
		ProcessCount: len(procs),
		Findings:     findings,
		EBPF:         e.ebpf.Status(),
		Cgroup:       e.cgroups.Status(),
		ServerTime:   time.Now(),
	}
	e.broadcast(Message{Type: "snapshot", Data: update})
}

func (e *Engine) eventLoop(ctx context.Context) {
	defer e.wg.Done()
	events := e.ebpf.Events()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-events:
			if !ok {
				return
			}
			if e.store != nil {
				if err := e.store.SaveEvent(ev); err != nil {
					log.Printf("persist event: %v", err)
				}
			}
			e.broadcast(Message{Type: "event", Data: ev})
		}
	}
}

func (e *Engine) Subscribe() (<-chan Message, func()) {
	ch := make(chan Message, 64)
	e.subMu.Lock()
	e.subs[ch] = struct{}{}
	e.subMu.Unlock()
	return ch, func() {
		e.subMu.Lock()
		if _, ok := e.subs[ch]; ok {
			delete(e.subs, ch)
			close(ch)
		}
		e.subMu.Unlock()
	}
}

func (e *Engine) broadcast(msg Message) {
	e.subMu.RLock()
	defer e.subMu.RUnlock()
	for ch := range e.subs {
		select {
		case ch <- msg:
		default:
			// Slow consumer: drop rather than blocking the sampling loop.
		}
	}
}

// normalizeTickData guarantees that collections sent over JSON are non-nil.
// encoding/json renders a nil slice as null, and a nil findings slice is the
// normal "no findings" case; the frontend expects arrays and would otherwise
// crash on null.length / null.map.
func normalizeTickData(snap *domain.SystemSnapshot, procs []domain.ProcessInfo, findings []domain.Finding) ([]domain.ProcessInfo, []domain.Finding) {
	if findings == nil {
		findings = []domain.Finding{}
	}
	if procs == nil {
		procs = []domain.ProcessInfo{}
	}
	if snap.CPU.PerCore == nil {
		snap.CPU.PerCore = []domain.CPUCore{}
	}
	if snap.Disk.IOs == nil {
		snap.Disk.IOs = []domain.DiskIO{}
	}
	if snap.Disk.Mounts == nil {
		snap.Disk.Mounts = []domain.DiskUsage{}
	}
	if snap.Network.Interfaces == nil {
		snap.Network.Interfaces = []domain.NetInterface{}
	}
	return procs, findings
}

func topByCPU(procs []domain.ProcessInfo, n int) []domain.ProcessInfo {
	cp := make([]domain.ProcessInfo, len(procs))
	copy(cp, procs)
	sort.Slice(cp, func(i, j int) bool {
		if cp[i].CPUPercent == cp[j].CPUPercent {
			return cp[i].RSS > cp[j].RSS
		}
		return cp[i].CPUPercent > cp[j].CPUPercent
	})
	if len(cp) > n {
		cp = cp[:n]
	}
	return cp
}

// --- accessors used by the API ---

func (e *Engine) LatestSnapshot() domain.SystemSnapshot {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.snap
}

func (e *Engine) LatestProcesses() []domain.ProcessInfo {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]domain.ProcessInfo, len(e.procs))
	copy(out, e.procs)
	return out
}

func (e *Engine) CurrentFindings() []domain.Finding {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]domain.Finding, len(e.findings))
	copy(out, e.findings)
	return out
}

func (e *Engine) EBPFStatus() domain.EBPFStatus     { return e.ebpf.Status() }
func (e *Engine) CgroupStatus() domain.CgroupStatus { return e.cgroups.Status() }
func (e *Engine) SystemInfo() domain.SystemInfo     { return e.sys.Info() }

func (e *Engine) Settings() domain.Settings {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.settings
}

func (e *Engine) UpdateSettings(s domain.Settings) error {
	if s.SampleIntervalMs < 200 || s.SampleIntervalMs > 60000 {
		return fmt.Errorf("sampleIntervalMs must be in [200, 60000]")
	}
	if s.PersistenceIntervalSec < 1 {
		s.PersistenceIntervalSec = 1
	}
	if s.HistoryPointLimit < 60 {
		s.HistoryPointLimit = 60
	}
	if s.HistoryRetentionHours < 1 {
		s.HistoryRetentionHours = 1
	}
	e.mu.Lock()
	e.settings = s
	e.cfg.PersistenceInterval = time.Duration(s.PersistenceIntervalSec) * time.Second
	e.cfg.HistoryPointLimit = s.HistoryPointLimit
	e.cfg.HistoryRetention = time.Duration(s.HistoryRetentionHours) * time.Hour
	e.mu.Unlock()
	e.an.SetConfig(s.Analytics)
	return nil
}

func (e *Engine) History(limit int) ([]storage.SamplePoint, error) {
	if e.store == nil {
		return nil, fmt.Errorf("storage unavailable")
	}
	return e.store.History(limit)
}

func (e *Engine) FindingsHistory(limit int) ([]domain.Finding, error) {
	if e.store == nil {
		return nil, fmt.Errorf("storage unavailable")
	}
	return e.store.ListFindings(limit)
}

func (e *Engine) Actions(limit int) ([]domain.ActionRecord, error) {
	if e.store == nil {
		return nil, fmt.Errorf("storage unavailable")
	}
	return e.store.ListActions(limit)
}

func (e *Engine) Events(limit int) ([]domain.SystemEvent, error) {
	if e.store == nil {
		return nil, fmt.Errorf("storage unavailable")
	}
	return e.store.ListEvents(limit)
}

func (e *Engine) ProcessDetail(pid int) (domain.ProcessDetail, error) {
	procs := e.LatestProcesses()
	var total uint64
	e.mu.RLock()
	total = e.snap.Memory.Total
	e.mu.RUnlock()
	d, err := e.proc.Detail(pid, total)
	if err != nil {
		return d, err
	}
	// Overlay the interval-based CPU numbers from the live list.
	for _, p := range procs {
		if p.PID == pid {
			d.CPUPercent = p.CPUPercent
			d.CPUPercentSystem = p.CPUPercentSystem
			d.MemoryPercent = p.MemoryPercent
			break
		}
	}
	cores := e.snap.CPU.LogicalCores
	if cores <= 0 {
		cores = 1
	}
	if d.CPUPercentSystem == 0 && d.CPUPercent > 0 {
		d.CPUPercentSystem = d.CPUPercent / float64(cores)
	}
	return d, nil
}

// Renice changes a process priority and records the action.
func (e *Engine) Renice(pid, nice int) (int, error) {
	got, err := e.procMgr.SetPriority(pid, nice)
	e.recordAction("renice", fmt.Sprintf("pid=%d", pid), fmt.Sprintf(`{"nice":%d}`, nice), got, err)
	return got, err
}

// Signal sends an allow-listed signal and records the action.
func (e *Engine) Signal(pid int, sig string) error {
	err := e.procMgr.Signal(pid, sig)
	e.recordAction("signal", fmt.Sprintf("pid=%d", pid), fmt.Sprintf(`{"signal":%q}`, sig), nil, err)
	return err
}

func (e *Engine) GetPriority(pid int) (int, error) {
	return e.procMgr.GetPriority(pid)
}

func (e *Engine) recordAction(action, target, params string, result interface{}, opErr error) {
	rec := domain.ActionRecord{
		Timestamp: time.Now(),
		Action:    action,
		Target:    target,
		Params:    params,
		Success:   opErr == nil,
	}
	if opErr != nil {
		rec.Result = "error"
		rec.Error = opErr.Error()
	} else {
		rec.Result = fmt.Sprintf("ok: %v", result)
	}
	if e.store != nil {
		if err := e.store.SaveAction(rec); err != nil {
			log.Printf("persist action: %v", err)
		}
	}
	e.broadcast(Message{Type: "action", Data: rec})
}

// --- cgroups ---

func (e *Engine) CgroupCreate(suffix string) (string, error) {
	name, err := e.cgroups.Create(suffix)
	e.recordAction("cgroup_create", suffix, "{}", name, err)
	return name, err
}

func (e *Engine) CgroupSetLimits(suffix string, cpuPercent float64, memBytes *uint64) error {
	if cpuPercent > 0 {
		if err := e.cgroups.SetCPULimit(suffix, cpuPercent); err != nil {
			e.recordAction("cgroup_cpu_limit", suffix, fmt.Sprintf(`{"percent":%g}`, cpuPercent), nil, err)
			return err
		}
	}
	if memBytes != nil {
		if err := e.cgroups.SetMemoryLimit(suffix, *memBytes); err != nil {
			e.recordAction("cgroup_memory_limit", suffix, fmt.Sprintf(`{"bytes":%d}`, *memBytes), nil, err)
			return err
		}
	}
	params := fmt.Sprintf(`{"cpuPercent":%g`, cpuPercent)
	if memBytes != nil {
		params += fmt.Sprintf(`,"memoryBytes":%d`, *memBytes)
	}
	params += "}"
	e.recordAction("cgroup_limits", suffix, params, nil, nil)
	return nil
}

func (e *Engine) CgroupAddPID(suffix string, pid int) error {
	err := e.cgroups.AddPID(suffix, pid)
	e.recordAction("cgroup_add_pid", suffix, fmt.Sprintf(`{"pid":%d}`, pid), nil, err)
	return err
}

func (e *Engine) CgroupStats(suffix string) (domain.CgroupStats, error) {
	return e.cgroups.Stats(suffix)
}

func (e *Engine) CgroupDelete(suffix string) error {
	err := e.cgroups.Delete(suffix)
	e.recordAction("cgroup_delete", suffix, "{}", nil, err)
	return err
}

// --- experiments ---

func (e *Engine) CreateExperiment(name, scenario string, dur float64, params map[string]interface{}) (int64, error) {
	if e.store == nil {
		return 0, fmt.Errorf("storage unavailable")
	}
	return e.store.CreateExperiment(name, scenario, dur, params)
}

func (e *Engine) RecordExperimentSample(id int64, snap domain.SystemSnapshot) error {
	if e.store == nil {
		return fmt.Errorf("storage unavailable")
	}
	return e.store.SaveExperimentSample(id, snap)
}

func (e *Engine) FinishExperiment(id int64, notes string) error {
	if e.store == nil {
		return fmt.Errorf("storage unavailable")
	}
	return e.store.FinishExperiment(id, notes)
}

func (e *Engine) AddExperimentResult(id int64, r storage.ExperimentResult) error {
	if e.store == nil {
		return fmt.Errorf("storage unavailable")
	}
	return e.store.AddExperimentResult(id, r)
}

func (e *Engine) ListExperiments(limit int) ([]storage.Experiment, error) {
	if e.store == nil {
		return nil, fmt.Errorf("storage unavailable")
	}
	return e.store.ListExperiments(limit)
}

func (e *Engine) GetExperiment(id int64) (storage.Experiment, error) {
	if e.store == nil {
		return storage.Experiment{}, fmt.Errorf("storage unavailable")
	}
	return e.store.GetExperiment(id)
}

func (e *Engine) ExperimentCSV(id int64) ([]string, error) {
	if e.store == nil {
		return nil, fmt.Errorf("storage unavailable")
	}
	return e.store.ExperimentSamplesCSV(id)
}
