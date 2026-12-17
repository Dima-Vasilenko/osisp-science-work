# Requirements, Domain Context and Technology Choices

This document maps the prototype to the technical specification
(`description.md`) and records the reasoning behind the main technology choices.
It also states what is intentionally out of scope.

## 1. Domain context

Linux exposes most observability data as virtual files. Reading those files
gives a consistent, dependency-free view of the system:

- `/proc/stat` — cumulative per-CPU jiffies and load average.
- `/proc/meminfo` — memory and swap counters, including `MemAvailable`.
- `/proc/mounts` + `statfs` — filesystems and space usage.
- `/proc/diskstats` — per-device IO counters.
- `/proc/net/dev` — per-interface network counters.
- `/proc/<pid>/stat|status|cmdline|io` — per-process identity, usage, command.
- `/proc/sys/...` — kernel tunables (security settings, sysctls).
- `/sys/fs/cgroup/...` — cgroups v2 controllers, limits and usage.

A monitoring tool typically combines **periodic polling** (cheap for aggregate
gauges, but blind between samples) with **event sources** such as eBPF
tracepoints (low-latency lifecycle events, but privileged and more complex).
Resource control uses the kernel's own mechanisms: scheduling priority
(`nice`/`setpriority`), signals, and cgroups v2 limits. The research part of the
prototype compares the cost of these collection methods under identical load.

## 2. Functional requirements coverage

| TZ requirement | Implementation |
|---|---|
| Dashboard: CPU, per-core, memory, swap, disk, network, load, uptime | `internal/monitoring/*`, `frontend/pages/Dashboard.tsx` |
| Live updates | 1 Hz WebSocket, `hooks/useLive.tsx` |
| Process list with CPU/memory/user/state/threads | `internal/process`, `Processes.tsx` |
| Process details, search, sort | `ProcessDetails.tsx`, API filters |
| Analytics rules and recommendations | `internal/analytics`, `Analytics.tsx` |
| Multi-sample confirmation (hysteresis) | consecutive-sample streaks + cooldown |
| History of warnings | SQLite `findings`, `/analytics/history` |
| Get/set process priority with verification | `processmgr.GetPriority/SetPriority` |
| Safe signal sending | allow-list + validation, `Signal` |
| cgroups v2 capability detection | `cgroups.detect`, `/cgroups/status` |
| Create test group, CPU/memory limits, add PIDs | `cgroups.Create/SetCPULimit/SetMemoryLimit/AddPID` |
| Show actual group usage | `cgroups.Stats` (`memory.current`, `cpu.stat`) |
| Delete test group | `cgroups.Delete` + API confirmation |
| Real eBPF events (exec/fork/exit) | `ebpf/src/proc_events.bpf.c` + `internal/ebpf` |
| Ring buffer delivery | BPF ring buffer + `cilium/ebpf/ringbuf` |
| Graceful unavailability | status reason shown in API/UI/logs |
| SQLite persistence (samples/findings/actions/events/experiments) | `internal/storage` |
| History limits and pruning | retention + point limit, `Prune` |
| CSV export | `/experiments/{id}/export.csv` |
| Reproducible experiments | `experiments/` workloads + comparison script |
| UI pages: Dashboard, Processes, Details, Analytics, Resources, Events, Settings | `frontend/src/pages/*` (+ Experiments) |

## 3. Technology choices and justification

**Go backend.** Single static binary, strong standard library (`net/http`,
`os`, `syscall`), easy concurrency for 1 Hz sampling + WebSocket fan-out, good
`/proc` parsing ergonomics, and first-class eBPF libraries. No framework is
needed for this scope.

**`net/http` with Go 1.22 method patterns.** Avoids a router dependency and
keeps handlers explicit (`GET /api/v1/...`). Static SPA fallback is built in.

**`gorilla/websocket`.** Mature, simple server-side WebSocket API with ping/pong
support; the frontend reconnects with backoff.

**`modernc.org/sqlite`.** Pure-Go SQLite driver: no cgo, reproducible builds,
same SQL schema. Suitable for a local prototype.

**`cilium/ebpf`.** Loads CO-RE objects and exposes ring buffers from pure Go,
so the main binary does not require libbpf at runtime. A reference **libbpf C
loader** is also provided (`ebpf/src/loader.c`) to satisfy the C/libbpf path and
to allow loading outside the Go process.

**React 18 + TypeScript + Vite.** Fast dev server, typed API models, and a
component model that fits a multi-page dashboard. `recharts` provides
time-series and gauge visuals without a heavy design system. Plain CSS keeps the
bundle and the learning surface small.

**Python load generators.** Portable, no compilation, easy to parameterise and
to reproduce across machines; workloads are fixed scripts, not user commands.

**eBPF C + CO-RE.** `vmlinux.h` from BTF plus `BPF_CORE_READ`-style access makes
the object portable across kernels; the build only needs clang and libbpf
headers.

## 4. Non-functional requirements

- **Real data only.** No synthetic dashboard values; unavailable capabilities
  are reported explicitly with reasons.
- **Safety first.** Localhost binding, no arbitrary command execution, protected
  process refusal, signal allow-list, confirmations and audit logging.
- **Graceful degradation.** Missing privileges, files or BTF never crash the
  app; they reduce functionality and are surfaced in the UI.
- **Bounded resources.** History retention and point limits; experiments are
  single-flight and time-bounded; eBPF consumer drops rather than blocking.
- **Reproducibility.** Deterministic workloads, recorded environment, raw CSV
  plus summary CSV, and a documented procedure.
- **Documentation.** Architecture, formulas, API, experiments, results,
  limitations and a demo runbook are included.

## 5. Security and privacy

- No authentication by design (single local operator); bind to `127.0.0.1`.
- No outbound network calls and no telemetry.
- No secrets are read or logged.
- Process control is restricted and audited; cgroup operations are confined to
  the configured test prefix.
- The API does not accept shell strings; workload selection is an enum and
  parameters are numeric and range-checked.

## 6. Explicit non-goals for v0.1

- Multi-host / remote monitoring, authentication, RBAC.
- Historical retention beyond the configured window; no external TSDB.
- Sub-second resolution or high-frequency event analytics.
- Full perf-based profiling or flame graphs.
- Container orchestration integration (only the host cgroup root is used).
- Automatic remediation: the tool recommends and offers explicit actions, but
  never changes resources without a confirmed user request.

## 7. Environment-dependent gaps

On the verified host the following cannot be exercised, so they are implemented
but not demonstrated live:

1. eBPF load/attach (uid 1000, `unprivileged_bpf_disabled=2`, no `CAP_BPF`).
2. cgroup creation/limit writes (no write access to `/sys/fs/cgroup`).
3. `perf stat` (no supported events under `perf_event_paranoid=4`).
4. Increasing priority / signalling other users' processes (permission model).

Each path returns a specific error/status. On a privileged host the same code
executes; no fallback to simulated data exists.
