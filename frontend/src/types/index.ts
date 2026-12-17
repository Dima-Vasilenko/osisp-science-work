export type Severity = 'info' | 'warning' | 'critical'
export type EventType = 'exec' | 'fork' | 'exit'

export interface CPUCore {
  id: number
  usagePercent: number
}

export interface CPUBreakdown {
  user: number
  system: number
  nice: number
  idle: number
  iowait: number
  irq: number
  softirq: number
  steal: number
}

export interface CPUStats {
  usagePercent: number
  logicalCores: number
  perCore: CPUCore[]
  breakdown: CPUBreakdown
  loadAvg: [number, number, number]
  uptimeSeconds: number
  intervalSeconds: number
}

export interface MemoryStats {
  total: number
  used: number
  free: number
  available: number
  buffers: number
  cached: number
  swapTotal: number
  swapUsed: number
  usagePercent: number
  swapPercent: number
}

export interface DiskUsage {
  device: string
  mountpoint: string
  fstype: string
  total: number
  used: number
  available: number
  usagePercent: number
}

export interface DiskIO {
  device: string
  readBytesPerSec: number
  writeBytesPerSec: number
  readOpsPerSec: number
  writeOpsPerSec: number
  totalReadBytes: number
  totalWriteBytes: number
}

export interface DiskStats {
  mounts: DiskUsage[]
  ios: DiskIO[]
}

export interface NetInterface {
  name: string
  rxBytesPerSec: number
  txBytesPerSec: number
  totalRxBytes: number
  totalTxBytes: number
  totalRxPackets: number
  totalTxPackets: number
}

export interface NetworkStats {
  interfaces: NetInterface[]
  totalRxBytesPerSec: number
  totalTxBytesPerSec: number
}

export interface SystemSnapshot {
  timestamp: string
  cpu: CPUStats
  memory: MemoryStats
  disk: DiskStats
  network: NetworkStats
}

export interface ProcessInfo {
  pid: number
  ppid: number
  name: string
  user: string
  state: string
  cpuPercent: number
  cpuPercentSystem: number
  memoryPercent: number
  rss: number
  vsz: number
  numThreads: number
  priority: number
  startTime: string
  uptimeSeconds: number
  readBytes: number
  writeBytes: number
  cmdlineAvailable: boolean
  cmdline?: string
}

export interface ProcessDetail extends ProcessInfo {
  exe?: string
  workingDir?: string
  rssLimit: number
  voluntaryCtxtSwitches: number
  involuntaryCtxtSwitches: number
  readBytesError?: string
  writeBytesError?: string
}

export interface Finding {
  id: number
  ruleId: string
  type: string
  severity: Severity
  pid?: number
  processName?: string
  measuredValue: number
  threshold: number
  unit: string
  message: string
  recommendation: string
  explanation: string
  timestamp: string
  active: boolean
}

export interface ActionRecord {
  id: number
  timestamp: string
  action: string
  target: string
  params: string
  result: string
  success: boolean
  error?: string
}

export interface SystemEvent {
  timestamp: string
  type: EventType
  pid: number
  ppid: number
  tgid: number
  comm: string
  exitCode?: number
}

export interface EBPFStatus {
  available: boolean
  enabled: boolean
  reason?: string
  kernelVersion?: string
  btfAvailable: boolean
  tracepoints: string[]
  eventsTotal: number
  lostEvents: number
  startedAt?: string
}

export interface CgroupStatus {
  enabled: boolean
  version: number
  mountpoint: string
  controllers: string[]
  currentCgroup: string
  canManage: boolean
  reason?: string
  testGroupPrefix: string
}

export interface CgroupStats {
  name: string
  path: string
  cpuMax: string
  memoryMax: string
  memoryCurrent: number
  cpuStatUsageUsec: number
  cpuUsagePercent: number
  pids: number[]
  applied: boolean
  verifiedNote?: string
}

export interface AnalyticsConfig {
  cpuThresholdPercent: number
  cpuSustainSamples: number
  memoryThresholdPercent: number
  processCpuThresholdPercent: number
  memoryGrowthMbPerMin: number
  memoryGrowthSamples: number
  diskReadMbPerSec: number
  diskWriteMbPerSec: number
  networkMbPerSec: number
  cooldownSeconds: number
}

export interface Settings {
  sampleIntervalMs: number
  historyPointLimit: number
  historyRetentionHours: number
  persistenceIntervalSec: number
  analytics: AnalyticsConfig
  ebpfEnabled: boolean
}

export interface SystemInfo {
  hostname: string
  os: string
  kernel: string
  architecture: string
  bootTime: string
  uptimeSeconds: number
  logicalCores: number
  totalMemory: number
  appVersion: string
  goVersion: string
}

export interface SamplePoint {
  timestamp: string
  cpu: number
  mem: number
  memUsed: number
  swap: number
  load1: number
  diskRead: number
  diskWrite: number
  netRx: number
  netTx: number
  perCore?: number[]
}

export interface DashboardResponse {
  snapshot: SystemSnapshot
  topProcesses: ProcessInfo[]
  processCount: number
  findings: Finding[]
  recentFindings: Finding[]
  history: SamplePoint[]
  systemInfo: SystemInfo
  ebpf: EBPFStatus
  cgroup: CgroupStatus
}

export interface SnapshotUpdate {
  snapshot: SystemSnapshot
  topProcesses: ProcessInfo[]
  processCount: number
  findings: Finding[]
  ebpf: EBPFStatus
  cgroup: CgroupStatus
  serverTime: string
}

export interface ExperimentResult {
  method: string
  metric: string
  value: number
  unit: string
  notes: string
}

export interface Experiment {
  id: number
  timestamp: string
  name: string
  scenario: string
  durationSec: number
  parameters: Record<string, unknown>
  notes: string
  finished: boolean
  results?: ExperimentResult[]
  samples: number
}
