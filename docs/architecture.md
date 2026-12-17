# Architecture

## 1. Overview

The prototype is a single Go binary that serves a REST API, a WebSocket stream
and the built React single-page application. Background goroutines sample the
system, update analytics, persist history, broadcast updates and consume eBPF
events.

```
┌──────────────────────────── Frontend (React/TS) ───────────────────────────┐
│ Dashboard · Processes · ProcessDetails · Analytics · Resources · Events     │
│ Experiments · Settings                                                     │
│ services/api.ts (REST)      hooks/useLive.tsx (WebSocket + reconnect)       │
└───────────────────────────────┬────────────────────────────────────────────┘
                                │ /api/v1/*, /ws
┌───────────────────────────────▼────────────────────────────────────────────┐
│ api.Server (net/http, Go 1.22 method patterns, SPA fallback)               │
│  handlers.go, ws.go                                                        │
└───────────────────────────────┬────────────────────────────────────────────┘
                                │
┌───────────────────────────────▼────────────────────────────────────────────┐
│ engine.Engine — orchestrates sampling, analytics, persistence, broadcast   │
│  engine.go, experiments.go                                                 │
└───┬───────────────┬───────────────┬────────────────┬───────────────┬───────┘
    │               │               │                │               │
 monitoring      process         analytics        resource        ebpf
 (cpu/mem/disk/  Collector       Engine           procMgr +       Collector
  network)                                       cgroups         (C + ringbuf)
    │               │               │                │               │
 /proc /sys      /proc/<pid>     rules           nice/signals    sched_process_*
                                 cgroups v2      cpu.max/memory.max
    │
 storage.SQLite (modernc.org/sqlite, no cgo)
```

Dependencies are deliberately small: Go standard library, `gorilla/websocket`,
`modernc.org/sqlite`, `cilium/ebpf`. No web framework, no ORM.

## 2. Sampling pipeline

Every `sampleIntervalMs` (default 1 s) the engine:

1. `monitoring.Monitor.Sample()` reads `/proc/stat`, `/proc/meminfo`,
   `/proc/mounts` + `statfs`, `/proc/diskstats`, `/proc/net/dev`.
2. `process.Collector.Sample(memTotal)` scans `/proc/<pid>/stat` (+ `status`,
   `cmdline`, `io`) with a worker pool.
3. The snapshot is stored in memory and passed to `analytics.Engine.Update`,
   which returns newly emitted findings.
4. Every `persistenceIntervalSec` (default 5 s) a lightweight sample and new
   findings are persisted.
5. Every sample is broadcast to WebSocket subscribers as a `snapshot` message;
   findings and eBPF events are broadcast as separate `finding` / `event`
   messages.
6. Periodically (retention window / point limit) old rows are pruned.

Read-only sampling and one-shot actions are independently serialized:
counters are under a mutex; experiments run in their own monitor instance so
they do not disturb the dashboard's delta baselines.

## 3. Monitoring algorithms and formulas

### CPU (`internal/monitoring/cpu`)

`/proc/stat` provides cumulative jiffies. For two snapshots:

```
Δtotal  = total_cur  − total_prev
Δidle   = (idle+iowait)_cur − (idle+iowait)_prev
busy    = Δtotal − Δidle
usage%  = clamp(busy / Δtotal × 100, 0, 100)
```

`iowait` is treated as non-busy (as `vmstat`/`top` commonly do). Breakdown
fields (user, nice, system, idle, iowait, irq, softirq, steal) are each
`Δfield/Δtotal × 100`. The same formula is applied per core. Counter resets
(`Δtotal ≤ 0`) yield 0. `loadavg` and `uptime` are read for display.

### Memory (`internal/monitoring/memory`)

Parse `/proc/meminfo` (values in kB):

```
used      = max(0, MemTotal − MemAvailable)      # matches `free`
available = MemAvailable, or MemFree+Buffers+Cached on old kernels
usage%    = used / MemTotal × 100
swapUsed  = SwapTotal − SwapFree
```

### Disk (`internal/monitoring/disk`)

- Mounts: parse `/proc/mounts`, skip pseudo filesystems (`proc`, `sysfs`,
  `cgroup2`, `tmpfs`-like entries are not in this list except real ones, etc.),
  call `statfs`, report total/used/available/usage%.
- IO: parse `/proc/diskstats`, convert sectors (`×512`) to bytes, compute
  per-second rates from counter deltas. Loop/RAM/floppy/optical devices are
  skipped. When a whole disk and its partitions are both present, partition
  entries are dropped to avoid double counting (`isPartitionOf`).

### Network (`internal/monitoring/network`)

Parse `/proc/net/dev`, skip `lo`, compute per-interface rx/tx bytes-per-second
and error/drop deltas; also expose totals.

### Processes (`internal/process`)

Parse `/proc/<pid>/stat`, locating the last `)` to support command names with
spaces and parentheses. Fields used: state, ppid, utime, stime, nice,
num_threads, starttime, vsize, rss. Then:

```
RSS            = rss_pages × page_size
CPU_percent    = Δ(utime+stime) / (Δt × USER_HZ) × 100      # 100 % = one core
CPU_system     = CPU_percent / logical_cores
Memory_percent = RSS / MemTotal × 100
Uptime         = uptime − starttime/USER_HZ
```

`USER_HZ` is 100 on supported architectures. IO counters come from `io`;
identity from `status`/`/etc/passwd`; command line from `cmdline`.

### Analytics (`internal/analytics`)

Rules require consecutive samples (hysteresis) and a per-rule cooldown:

| Rule | Condition | Sustain | Default threshold |
|---|---|---|---|
| `high_cpu` | aggregate CPU ≥ threshold | `CPUSustainSamples` | 85 % |
| `high_memory` | memory usage ≥ threshold | 1 | 90 % |
| `high_disk_io` | read or write ≥ threshold | `CPUSustainSamples` | 200 MB/s |
| `high_network` | rx+tx ≥ threshold | `CPUSustainSamples` | 100 MB/s |
| `process_high_cpu` | process CPU ≥ threshold | `CPUSustainSamples` | 60 % |
| `process_memory_growth` | RSS slope ≥ threshold | `MemoryGrowthSamples` | 50 MB/min |

Memory-growth slope uses least squares over the last N RSS points:

```
x = minutes since first point, y = MiB
slope = (n·Σxy − Σx·Σy) / (n·Σx² − (Σx)²)
```

Every finding carries the measured value, threshold, unit, human message,
recommendation, and an `explanation` stating the rule and data source. Severity
becomes `critical` for CPU ≥95 % or memory ≥95 %.

## 4. Resource management

### Processes (`internal/resource/processmgr`)

- `GetPriority`: `getpriority(2)` returns `20 − nice`, so the raw value is
  converted back with `20 − raw`.
- `SetPriority`: validates `−20 ≤ nice ≤ 19`, refuses PID ≤2, the monitor
  itself, its parent and protected kernel names; checks ownership
  (same uid or root); calls `setpriority`; re-reads and verifies the value.
- `Signal`: allow-list only, same validation, then `kill(2)`.

### cgroups v2 (`internal/resource/cgroups`)

- Detects `cgroup.controllers` and write access to the root.
- Group names must match `^[a-zA-Z0-9][a-zA-Z0-9_-]{0,31}$` and are always
  created as `<prefix><suffix>` (default `lrm-test-`).
- Requires `cpu` and `memory` controllers; enables them in the parent
  `cgroup.subtree_control`.
- CPU limit writes `cpu.max = <quota> <period>` with period 100000 µs and
  quota = `percent × period / 100`.
- Memory limit writes `memory.max` (0 means `max`).
- Add PID validates the PID and writes it to `cgroup.procs`.
- Stats read `memory.current`, `cpu.stat` (`usage_usec`) and compute CPU% from
  usage deltas; applied limits are read back and compared.
- Delete refuses if the group contains foreign PIDs; otherwise moves the
  application's own PIDs to the root and removes the group. The API requires
  `confirm=true`.

## 5. eBPF component (`ebpf/`)

- `include/vmlinux.h` generated from BTF with `bpftool`.
- `include/event.h` shared event ABI (type, pid, ppid, tgid, comm, exit code,
  timestamp).
- `src/proc_events.bpf.c`: raw tracepoints `sched_process_exec`,
  `sched_process_fork`, `sched_process_exit`; events are submitted to a BPF ring
  buffer; a per-CPU array counts lost events. CO-RE relocations are used for
  kernel struct access.
- `internal/ebpf/collector.go`: loads the object with `cilium/ebpf`, attaches
  the raw tracepoints, consumes the ring buffer, converts events and updates
  counters. If load/attach fails (permissions, missing BTF/object), it stores a
  precise reason and reports `available=false`; the rest of the application is
  unaffected.
- `src/loader.c`: reference libbpf user-space loader (skeleton-free) for
  environments where the C toolchain path is preferred. Built by
  `make loader`.

eBPF events are lifecycle telemetry, not performance measurements, and are
presented as such.

## 6. REST API

Base path `/api/v1` (all JSON):

| Method | Path | Purpose |
|---|---|---|
| GET | `/health` | liveness, version |
| GET | `/system/info` | host, kernel, cores, RAM, versions |
| GET | `/dashboard` | snapshot, top processes, findings, ebpf/cgroup status, history |
| GET | `/processes?sort=&limit=` | process list |
| GET | `/processes/{pid}` | process detail |
| GET | `/processes/{pid}/priority` | current nice value |
| POST | `/processes/{pid}/renice` | `{nice, confirm}` |
| POST | `/processes/{pid}/signal` | `{signal, confirm}` |
| GET | `/analytics` | current findings + recommendations |
| GET | `/analytics/history?limit=` | persisted findings |
| GET | `/actions?limit=` | audit log |
| GET | `/events?limit=` | persisted eBPF events |
| GET | `/ebpf/status` | availability, reason, counters |
| GET | `/cgroups/status` | cgroups v2 detection |
| POST | `/cgroups` | `{name, confirm}` create test group |
| POST | `/cgroups/{name}/limits` | `{cpuPercent?, memoryBytes?}` |
| POST | `/cgroups/{name}/pids` | `{pid}` add process |
| GET | `/cgroups/{name}/stats` | verified usage |
| DELETE | `/cgroups/{name}?confirm=true` | safe delete |
| GET | `/settings` | runtime settings |
| PUT | `/settings` | update sampling/analytics/retention |
| GET | `/experiments?limit=` | experiment history |
| POST | `/experiments` | create metadata row |
| POST | `/experiments/run` | `{name, scenario, workload, durationSec, parameters}` |
| GET | `/experiments/{id}` | experiment + results + sample count |
| POST | `/experiments/{id}/finish` | manual finish |
| POST | `/experiments/{id}/results` | add a summary result |
| GET | `/experiments/{id}/export.csv` | raw samples CSV |

`GET /ws` upgrades to WebSocket. Messages: `hello`, `snapshot`
(`SnapshotUpdate`), `finding`, `event`, `action`. The server sends ping frames
and the client reconnects with backoff.

## 7. Storage

SQLite schema (created automatically):

- `system_samples` — timestamp, CPU%, memory%, used memory, swap%, load1,
  disk read/write, net rx/tx, per-core JSON.
- `findings` — timestamp, rule id, type, severity, PID/name, measured,
  threshold, unit, message, recommendation, explanation, active.
- `actions` — timestamp, action, target, params, result, success, error.
- `events` — timestamp, type, pid/ppid/tgid, comm, exit code.
- `experiments` — timestamp, name, scenario, duration, parameters JSON, notes,
  finished.
- `experiment_samples` — per-second CPU/memory/disk/net for an experiment.
- `experiment_results` — method, metric, value, unit, notes.

Retention is controlled by `historyRetentionHours` and `historyPointLimit`
(default 24 h / 720 points); `Prune` deletes old rows and caps the newest
points.

## 8. Concurrency and lifecycle

- Sampling goroutine (engine loop) with `sync.RWMutex` around readable state.
- Process collector uses a bounded worker pool.
- WebSocket hub holds subscriber channels under a mutex; slow clients are
  dropped rather than blocking sampling.
- Experiments are mutually exclusive (`expMu`/`expRunning`) and use
  `context` with a timeout; the workload process is killed at the end.
- Graceful shutdown cancels the loop, closes subscribers and stops the eBPF
  collector, releasing ring buffer/link resources.

## 9. Error handling

- Missing/unreadable `/proc` files skip the affected process or interface.
- eBPF and cgroup unavailability are first-class status fields with reasons.
- Destructive operations validate, require confirmation, and record failures
  in the audit log.
- API errors use JSON `{"error": "..."}` with appropriate status codes
  (400 invalid input, 403 policy refusal, 404 missing, 409 conflict, 500).
