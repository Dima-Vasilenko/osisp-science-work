// Package domain contains the shared data structures and API contracts that are
// used by the monitoring, analytics, resource management and API layers.
package domain

import "time"

// CPUStats is a single measurement of aggregate and per-core CPU utilisation.
type CPUStats struct {
	// UsagePercent is the aggregate busy percentage over the interval between the
	// previous and the current sample. It is computed from cumulative /proc/stat
	// counters, never from a single read.
	UsagePercent float64 `json:"usagePercent"`
	// LogicalCores is the number of online logical CPUs.
	LogicalCores int `json:"logicalCores"`
	// PerCore holds per-logical-CPU utilisation for the same interval.
	PerCore []CPUCore `json:"perCore"`
	// Breakdown holds the aggregate component percentages for the interval.
	Breakdown CPUBreakdown `json:"breakdown"`
	// LoadAvg is the 1, 5 and 15 minute load average from /proc/loadavg.
	LoadAvg [3]float64 `json:"loadAvg"`
	// UptimeSeconds is the system uptime in seconds.
	UptimeSeconds float64 `json:"uptimeSeconds"`
	// IntervalSeconds is the measurement interval used for the delta.
	IntervalSeconds float64 `json:"intervalSeconds"`
}

type CPUCore struct {
	ID           int     `json:"id"`
	UsagePercent float64 `json:"usagePercent"`
}

type CPUBreakdown struct {
	User    float64 `json:"user"`
	System  float64 `json:"system"`
	Nice    float64 `json:"nice"`
	Idle    float64 `json:"idle"`
	IOWait  float64 `json:"iowait"`
	IRQ     float64 `json:"irq"`
	SoftIRQ float64 `json:"softirq"`
	Steal   float64 `json:"steal"`
}

// MemoryStats is a snapshot of /proc/meminfo converted to bytes.
type MemoryStats struct {
	Total        uint64  `json:"total"`
	Used         uint64  `json:"used"`
	Free         uint64  `json:"free"`
	Available    uint64  `json:"available"`
	Buffers      uint64  `json:"buffers"`
	Cached       uint64  `json:"cached"`
	SwapTotal    uint64  `json:"swapTotal"`
	SwapUsed     uint64  `json:"swapUsed"`
	UsagePercent float64 `json:"usagePercent"`
	SwapPercent  float64 `json:"swapPercent"`
}

// DiskUsage describes a mounted filesystem.
type DiskUsage struct {
	Device       string  `json:"device"`
	Mountpoint   string  `json:"mountpoint"`
	Fstype       string  `json:"fstype"`
	Total        uint64  `json:"total"`
	Used         uint64  `json:"used"`
	Available    uint64  `json:"available"`
	UsagePercent float64 `json:"usagePercent"`
}

// DiskIO describes cumulative and per-second block device IO counters.
type DiskIO struct {
	Device           string  `json:"device"`
	ReadBytesPerSec  float64 `json:"readBytesPerSec"`
	WriteBytesPerSec float64 `json:"writeBytesPerSec"`
	ReadOpsPerSec    float64 `json:"readOpsPerSec"`
	WriteOpsPerSec   float64 `json:"writeOpsPerSec"`
	TotalReadBytes   uint64  `json:"totalReadBytes"`
	TotalWriteBytes  uint64  `json:"totalWriteBytes"`
}

type DiskStats struct {
	Mounts []DiskUsage `json:"mounts"`
	IOs    []DiskIO    `json:"ios"`
}

// NetInterface describes cumulative and per-second network counters.
type NetInterface struct {
	Name           string  `json:"name"`
	RxBytesPerSec  float64 `json:"rxBytesPerSec"`
	TxBytesPerSec  float64 `json:"txBytesPerSec"`
	TotalRxBytes   uint64  `json:"totalRxBytes"`
	TotalTxBytes   uint64  `json:"totalTxBytes"`
	TotalRxPackets uint64  `json:"totalRxPackets"`
	TotalTxPackets uint64  `json:"totalTxPackets"`
}

type NetworkStats struct {
	Interfaces         []NetInterface `json:"interfaces"`
	TotalRxBytesPerSec float64        `json:"totalRxBytesPerSec"`
	TotalTxBytesPerSec float64        `json:"totalTxBytesPerSec"`
}

// SystemSnapshot is the full set of system-wide counters for one sampling tick.
type SystemSnapshot struct {
	Timestamp time.Time    `json:"timestamp"`
	CPU       CPUStats     `json:"cpu"`
	Memory    MemoryStats  `json:"memory"`
	Disk      DiskStats    `json:"disk"`
	Network   NetworkStats `json:"network"`
}

// ProcessInfo is the per-process view. CPUPercent is normalised to a single
// logical CPU (100% == one fully busy core, matching `top`). CPUPercentSystem is
// that value divided by the number of logical CPUs (100% == whole machine).
type ProcessInfo struct {
	PID              int       `json:"pid"`
	PPID             int       `json:"ppid"`
	Name             string    `json:"name"`
	User             string    `json:"user"`
	State            string    `json:"state"`
	CPUPercent       float64   `json:"cpuPercent"`
	CPUPercentSystem float64   `json:"cpuPercentSystem"`
	MemoryPercent    float64   `json:"memoryPercent"`
	RSS              uint64    `json:"rss"`
	VSZ              uint64    `json:"vsz"`
	NumThreads       int       `json:"numThreads"`
	Priority         int       `json:"priority"`
	StartTime        time.Time `json:"startTime"`
	UptimeSeconds    float64   `json:"uptimeSeconds"`
	ReadBytes        uint64    `json:"readBytes"`
	WriteBytes       uint64    `json:"writeBytes"`
	// CmdlineAvaialble is false when /proc/<pid>/cmdline is not readable.
	CmdlineAvailable bool   `json:"cmdlineAvailable"`
	Cmdline          string `json:"cmdline,omitempty"`
}

// ProcessDetail adds extra fields to ProcessInfo.
type ProcessDetail struct {
	ProcessInfo
	Exe                     string `json:"exe,omitempty"`
	WorkingDir              string `json:"workingDir,omitempty"`
	RSSLimit                uint64 `json:"rssLimit"`
	VoluntaryCtxtSwitches   uint64 `json:"voluntaryCtxtSwitches"`
	InvoluntaryCtxtSwitches uint64 `json:"involuntaryCtxtSwitches"`
	// ReadBytesError / WriteBytesError describe why IO counters are unavailable.
	ReadBytesError  string `json:"readBytesError,omitempty"`
	WriteBytesError string `json:"writeBytesError,omitempty"`
}

// Severity levels for analytics findings.
type Severity string

const (
	SeverityInfo     Severity = "info"
	SeverityWarning  Severity = "warning"
	SeverityCritical Severity = "critical"
)

// Finding is a single analytics rule result.
type Finding struct {
	ID             int64    `json:"id"`
	RuleID         string   `json:"ruleId"`
	Type           string   `json:"type"`
	Severity       Severity `json:"severity"`
	PID            int      `json:"pid,omitempty"`
	ProcessName    string   `json:"processName,omitempty"`
	MeasuredValue  float64  `json:"measuredValue"`
	Threshold      float64  `json:"threshold"`
	Unit           string   `json:"unit"`
	Message        string   `json:"message"`
	Recommendation string   `json:"recommendation"`
	// Explanation describes the data and rule logic that produced the finding.
	Explanation string    `json:"explanation"`
	Timestamp   time.Time `json:"timestamp"`
	Active      bool      `json:"active"`
}

// ActionRecord is an audit record for a control operation.
type ActionRecord struct {
	ID        int64     `json:"id"`
	Timestamp time.Time `json:"timestamp"`
	Action    string    `json:"action"`
	Target    string    `json:"target"`
	Params    string    `json:"params"`
	Result    string    `json:"result"`
	Success   bool      `json:"success"`
	Error     string    `json:"error,omitempty"`
}

// EventType classifies an eBPF lifecycle event.
type EventType string

const (
	EventExec EventType = "exec"
	EventFork EventType = "fork"
	EventExit EventType = "exit"
)

// SystemEvent is a lifecycle event produced by the eBPF collector.
type SystemEvent struct {
	Timestamp time.Time `json:"timestamp"`
	Type      EventType `json:"type"`
	PID       int       `json:"pid"`
	PPID      int       `json:"ppid"`
	TGID      int       `json:"tgid"`
	Comm      string    `json:"comm"`
	ExitCode  int       `json:"exitCode,omitempty"`
	Lost      bool      `json:"lost,omitempty"`
}

// EBPFStatus describes the runtime state of the eBPF collector.
type EBPFStatus struct {
	Available     bool      `json:"available"`
	Enabled       bool      `json:"enabled"`
	Reason        string    `json:"reason,omitempty"`
	KernelVersion string    `json:"kernelVersion,omitempty"`
	BTFAvailable  bool      `json:"btfAvailable"`
	Tracepoints   []string  `json:"tracepoints"`
	EventsTotal   uint64    `json:"eventsTotal"`
	LostEvents    uint64    `json:"lostEvents"`
	StartedAt     time.Time `json:"startedAt,omitempty"`
}

// CgroupControllerStatus captures host capabilities for cgroups v2.
type CgroupStatus struct {
	Enabled         bool     `json:"enabled"`
	Version         int      `json:"version"`
	Mountpoint      string   `json:"mountpoint"`
	Controllers     []string `json:"controllers"`
	CurrentCgroup   string   `json:"currentCgroup"`
	CanManage       bool     `json:"canManage"`
	Reason          string   `json:"reason,omitempty"`
	TestGroupPrefix string   `json:"testGroupPrefix"`
}

// CgroupLimits is the applied configuration of a managed group.
type CgroupLimits struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	CPUMax    string `json:"cpuMax"`
	MemoryMax string `json:"memoryMax"`
	PIDs      []int  `json:"pids"`
}

// CgroupStats is the actual usage of a managed group (read from cgroup files).
type CgroupStats struct {
	Name             string  `json:"name"`
	Path             string  `json:"path"`
	CPUMax           string  `json:"cpuMax"`
	MemoryMax        string  `json:"memoryMax"`
	MemoryCurrent    uint64  `json:"memoryCurrent"`
	CPUStatUsageUsec uint64  `json:"cpuStatUsageUsec"`
	CPUUsagePercent  float64 `json:"cpuUsagePercent"`
	PIDs             []int   `json:"pids"`
	Applied          bool    `json:"applied"`
	VerifiedNote     string  `json:"verifiedNote,omitempty"`
}

// Settings holds user-tunable configuration exposed over the API.
type Settings struct {
	SampleIntervalMs       int             `json:"sampleIntervalMs"`
	HistoryPointLimit      int             `json:"historyPointLimit"`
	HistoryRetentionHours  int             `json:"historyRetentionHours"`
	PersistenceIntervalSec int             `json:"persistenceIntervalSec"`
	Analytics              AnalyticsConfig `json:"analytics"`
	EBPFEnabled            bool            `json:"ebpfEnabled"`
}

type AnalyticsConfig struct {
	CPUThresholdPercent        float64 `json:"cpuThresholdPercent"`
	CPUSustainSamples          int     `json:"cpuSustainSamples"`
	MemoryThresholdPercent     float64 `json:"memoryThresholdPercent"`
	ProcessCPUThresholdPercent float64 `json:"processCpuThresholdPercent"`
	MemoryGrowthMBPerMin       float64 `json:"memoryGrowthMbPerMin"`
	MemoryGrowthSamples        int     `json:"memoryGrowthSamples"`
	DiskReadMBPerSec           float64 `json:"diskReadMbPerSec"`
	DiskWriteMBPerSec          float64 `json:"diskWriteMbPerSec"`
	NetworkMBPerSec            float64 `json:"networkMbPerSec"`
	CooldownSeconds            int     `json:"cooldownSeconds"`
}

// SystemInfo is mostly static host information for the Settings screen.
type SystemInfo struct {
	Hostname      string    `json:"hostname"`
	OS            string    `json:"os"`
	Kernel        string    `json:"kernel"`
	Architecture  string    `json:"architecture"`
	BootTime      time.Time `json:"bootTime"`
	UptimeSeconds float64   `json:"uptimeSeconds"`
	LogicalCores  int       `json:"logicalCores"`
	TotalMemory   uint64    `json:"totalMemory"`
	AppVersion    string    `json:"appVersion"`
	GoVersion     string    `json:"goVersion"`
}
