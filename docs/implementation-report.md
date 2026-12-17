# Implementation Report

## 1. What was built

A single Go server plus a React SPA covering all functional areas of the
specification:

| Module | Location | Responsibility |
|---|---|---|
| API + WebSocket | `backend/internal/api` | REST routes, SPA fallback, WS hub, confirmations |
| Engine | `backend/internal/engine` | sampling loop, analytics update, persistence, broadcast, experiments |
| System monitoring | `backend/internal/monitoring` (+ cpu/memory/disk/network) | real `/proc` `/sys` data |
| Process monitoring | `backend/internal/process` | per-process stat/status/io/cmdline with worker pool |
| Analytics | `backend/internal/analytics` | explainable rule engine, recommendations, history |
| Process control | `backend/internal/resource/processmgr` | priority get/set with verification, signal allow-list |
| cgroups v2 | `backend/internal/resource/cgroups` | detect, create test group, limits, stats, safe delete |
| eBPF | `backend/internal/ebpf`, `ebpf/` | CO-RE C program, ring buffer, status, lost counter, C loader |
| Storage | `backend/internal/storage` | SQLite schema, samples/findings/actions/events/experiments, CSV, prune |
| Config | `backend/internal/config` | defaults + JSON + env overrides |
| Frontend | `frontend/src` | 8 pages, live updates, charts, forms, confirm dialogs |
| Experiments | `experiments/` | four workloads, comparison and API driver scripts, results |

Detailed formulas are in `docs/architecture.md`; results in
`docs/experiment-results.md`; methodology in
`docs/research-methodology.md`.

## 2. Verification log (actual commands)

### Build

```
$ make deps            # libbpf headers already present in third_party/sysroot
$ make -B ebpf         # clang ... -target bpf ... -> ebpf/proc_events.bpf.o (5 harmless vmlinux.h warnings)
$ make loader          # gcc ... libbpf.a libelf.a -lz -l:libzstd.so.1 -> bin/lrm-ebpf-loader
$ make backend         # -> bin/lrm-server
$ cd frontend && npm install && npm run build
  tsc --noEmit: OK
  vite build: 644 modules, dist/index.html, CSS 11.83 kB, JS 647.29 kB (gzip ~182 kB)
```

### Tests

```
$ cd backend && go test ./...
ok  internal/analytics
ok  internal/monitoring/cpu
ok  internal/monitoring/disk
ok  internal/monitoring/memory
ok  internal/process
ok  internal/resource/cgroups
ok  internal/resource/processmgr
ok  internal/storage
$ go vet ./...        # clean
$ npx tsc --noEmit    # clean
```

Covered: CPU delta math (including iowait and counter resets), meminfo
derivation and fallback, disk partition de-duplication and device filtering,
`/proc/<pid>/stat` parsing with parentheses in `comm`, every analytics rule +
sustain + cooldown + RSS slope, storage round-trips and pruning, cgroup
create/validation/duplicate/no-controller cases, process priority/signal policy.

Two real bugs were found and fixed. `GetExperiment` did not populate the
`samples` count (the UI showed 0); it now executes a `COUNT(*)`. Separately, the
WebSocket snapshot sent `null` for `findings` when there were none (Go nil
slice), while the REST dashboard sent `[]`; after the first live update the
frontend called `.length` on `null` and React unmounted, leaving a blank page.
Tick data is now normalized to non-nil slices, API list results return `[]`,
the frontend applies defensive defaults, and an `ErrorBoundary` shows an error
screen instead of a blank page. A WS regression test asserts every collection is
a JSON array.

### Live API smoke (server on 127.0.0.1:18082, fresh DB)

```
GET /api/v1/health            -> {"status":"ok","version":"0.1.0-research"}
GET /                        -> 200 text/html (SPA)
GET /experiments (deep link) -> 200 (SPA fallback)
GET /api/v1/dashboard        -> CPU 15.4%, 12 cores, memory 59.1%, 446 processes
GET /api/v1/system/info      -> kernel 7.0.0-44, 12 cores, 16033210368 bytes, go1.27.1
GET /api/v1/ebpf/status      -> available=false, reason: unprivileged_bpf_disabled=2
GET /api/v1/cgroups/status   -> enabled=true, canManage=false, reason: permission denied
GET /api/v1/processes        -> real processes (code, gnome-shell, gopls, ...)
```

Destructive-operation checks:

```
POST /processes/<sleep>/renice {nice:10}                  -> 400 requires confirm
POST /processes/<sleep>/renice {nice:10,confirm:true}     -> 200, priority verified = 10
POST /processes/1/renice {nice:5,confirm:true}            -> 403 refused (systemd)
POST /processes/<sleep>/signal {SIGSEGV,confirm:true}      -> 403 signal not allowed
GET  /actions                                             -> audit entries for the above
```

Experiments (all four workloads, live):

```
cpu    6 s, 2 workers -> 6 samples, avg 22.47 %, peak 26.06 %
memory 4 s, 64 MiB    -> 4 samples, completed
io     4 s, 16 MiB    -> 4 samples, 720+ MiB written
fork   4 s, 10/s      -> 4 samples, completed
GET /experiments/1/export.csv -> header + real per-second rows
```

eBPF graceful failure (both loaders):

```
bin/lrm-ebpf-loader ./ebpf/proc_events.bpf.o
libbpf: Error in bpf_object__probe_loading(): Operation not permitted ...
load ./ebpf/proc_events.bpf.o failed: Operation not permitted (need root/CAP_BPF and BTF)
Go collector: available=false with the same explanatory reason
```

## 3. Design decisions worth noting

- **Real-data discipline.** Every gauge traces to a kernel file; capability
  failure is a status, never a hidden zero. This is visible in `ebpf`/`cgroup`
  objects and UI notices.
- **Explainability.** Findings include the rule, measured value, threshold,
  data source and an actionable recommendation; they are persisted so history
  survives restarts.
- **Safety over convenience.** Confirmation flags, protected processes, prefix
  enforcement, foreign-PID refusal on cgroup deletion and a full audit log.
- **Two eBPF loaders.** The default `cilium/ebpf` path keeps the Go binary
  self-contained; the C libbpf loader demonstrates the classic libbpf workflow.
  The C object is shared (CO-RE), and the build fetches headers without root.
- **Experiment isolation.** Experiments use their own monitor instance and are
  single-flight, so they do not corrupt dashboard deltas or run concurrently.

## 4. Limitations observed

- The host cannot load eBPF, write cgroups or use `perf`; those features are
  implemented and verified only up to the permission boundary. This is
  documented in the UI, API reasons, README and results.
- CPU-overhead measurements are noisy on the shared host (frequency scaling);
  medians and raw data are reported rather than a single misleading average.
- The comparison uses Python workloads; absolute times are workload-specific.
- Static SPA is served by the Go process (single-origin), which is intended for
  a local demo; a separate CDN deployment would need CORS/reverse-proxy config.
- No authentication (local single-operator scope).

## 5. Demo runbook

1. `make build && make run`; open `http://127.0.0.1:8080`.
2. Dashboard: confirm CPU/memory match `vmstat 1` / `free -b`; note the eBPF and
   cgroup capability notices.
3. Processes: sort by CPU; open a process; inspect detail fields.
4. Experiments: run `cpu` with 2 workers for 30 s.
5. Watch Dashboard/Analytics update live; after the sustain window a
   `high_cpu` / `process_high_cpu` finding appears with a recommendation.
6. Processes: find `cpu_burn.py`; renice it (confirm); see the verified value.
7. Settings: view system info and the action audit log.
8. Experiments: open the finished run, inspect summary metrics, download CSV.
9. Optional: `experiments/scripts/run_comparison.py` for overhead results.

## 6. Conclusion

The prototype meets the v0.1 functional scope with real data and reproducible
experiments. The most important empirical finding is workload-dependent cost:
1 Hz `/proc` polling is effectively free for CPU-bound work but costly for
short syscall-heavy work, while `strace` is prohibitively expensive there. The
eBPF and cgroup paths are complete and safe but not exercisable on this
unprivileged host; enabling them requires root or the corresponding
capabilities, after which the existing code and metrics apply unchanged.
