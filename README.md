# Linux Resource Monitor & Analyzer — Research Prototype v0.1

A local Linux monitoring and analysis application that collects **real** data from
`/proc`, `/sys` and cgroups v2, detects performance problems with explainable
rules, records process lifecycle events from a real eBPF C program, offers safe
process/resource control, and supports reproducible monitoring-overhead
experiments.

Nothing on the dashboard is simulated: every CPU, memory, disk, network and
process value comes from kernel interfaces. Features that the host does not
permit (for example eBPF without `CAP_BPF`) are reported as unavailable with the
exact reason instead of being faked.

---

## Verified environment

| Item | Value |
|---|---|
| OS | Ubuntu 24.04.5 LTS |
| Kernel | 7.0.0-44-generic |
| CPUs / RAM | 12 logical CPUs / 16,033,210,368 bytes (~14.9 GiB) |
| Go | 1.27.1 |
| Node / npm | 20.19.6 / 10.8.2 |
| Clang / GCC | 18.1.3 / 13.3.0 |
| Python | 3.12.3 |
| cgroups | v2 (`cpuset cpu io memory hugetlb pids rdma misc dmem`) |
| BTF | `/sys/kernel/btf/vmlinux` present; `bpftool` available |
| Privileges | uid 1000, no effective capabilities, `sudo` needs a password |
| Security sysctls | `unprivileged_bpf_disabled=2`, `perf_event_paranoid=4` |

Consequences in this environment (all handled gracefully and documented):
eBPF programs cannot be loaded, cgroup write operations are denied, and `perf`
is blocked. The application still runs and shows the real reason in the UI/API.

---

## Features

- **Dashboard** — aggregate and per-core CPU, memory/swap, disk usage and IO,
  network throughput, load average, uptime, top processes, live history.
- **Processes** — full process list with interval CPU%, memory share, RSS/VSZ,
  user, state, threads, priority; sortable, searchable, auto-refreshing.
- **Process details** — command line, executable, cwd, IO counters, context
  switches, `RSSLimit`, start time; renice and allow-listed signals with
  explicit confirmation and an audit log.
- **Analytics** — explainable rule engine with hysteresis, cooldown and
  recommendations: sustained high CPU, high memory, high disk IO, high network,
  per-process high CPU, per-process memory growth.
- **Resource management** — cgroups v2 detection, creation of a dedicated
  `lrm-test-*` group, CPU quota (`cpu.max`), memory limit (`memory.max`),
  PID assignment, verified usage, safe deletion with confirmation.
- **System events** — real eBPF `sched_process_exec/fork/exit` events via a BPF
  ring buffer, with lost-event accounting and explicit unavailability status.
- **Experiments** — allow-listed load generators, automatic 1 Hz sampling,
  SQLite persistence, CSV export, comparison of monitoring overhead.
- **Storage** — SQLite (pure-Go driver) for samples, findings, actions, events,
  experiments and results, with retention/pruning.
- **Frontend** — React 18 + TypeScript + Vite, dark dashboard-style UI, live
  updates over WebSocket, loading/error/empty states.

---

## Architecture

```
React + TypeScript (Vite)  ── HTTP REST + WebSocket ──  Go backend (net/http, gorilla/websocket)
                                                              │
        ┌───────────────┬───────────────┬─────────────────────┼──────────────────┐
        │               │               │                     │                  │
   Monitor          Analytics       Resource Mgr          eBPF Collector      Storage
 /proc /sys        rule engine     processes + cgroups   C program + ringbuf  SQLite
        │               │               │                     │                  │
   cpu/mem/disk/net  findings       nice/signals          sched_process_*     retention
   processes         recommendations cpu.max/memory.max   (cilium/ebpf or      CSV export
                                     verified stats       libbpf C loader)
```

Detailed design, data flow, formulas and the database schema are in
[`docs/architecture.md`](docs/architecture.md).

---

## Quick start

```bash
# 1. Fetch libbpf/elf headers into a local sysroot (no root required).
make deps

# 2. Build the eBPF object, the Go server and the frontend.
make build

# 3. Run (serves the built SPA and the API on 127.0.0.1:8080).
make run
# open http://127.0.0.1:8080
```

Development mode (hot reload) uses two terminals:

```bash
cd backend && go run ./cmd/server     # API on :8080
cd frontend && npm run dev            # Vite on :5173, proxies /api and /ws
```

Optional reference eBPF loader (requires root at runtime):

```bash
make loader
sudo ./bin/lrm-ebpf-loader ./ebpf/proc_events.bpf.o
```

### Configuration

Settings are loaded from defaults, then an optional JSON file (`-config`), then
environment overrides. See [`config.example.json`](config.example.json).

| Environment variable | Meaning | Default |
|---|---|---|
| `LRM_LISTEN_ADDR` | HTTP listen address | `127.0.0.1:8080` |
| `LRM_PROC_ROOT` | procfs root | `/proc` |
| `LRM_SYS_ROOT` | sysfs root | `/sys` |
| `LRM_DB_PATH` | SQLite path | `data/monitor.db` |
| `LRM_STATIC_DIR` | built frontend directory | `frontend/dist` |
| `LRM_EBPF_OBJECT` | compiled eBPF object | `ebpf/proc_events.bpf.o` |
| `LRM_CGROUP_ROOT` | cgroup v2 mount | `/sys/fs/cgroup` |
| `LRM_EBPF_ENABLED` | `1`/`true` to enable eBPF | `true` |
| `LRM_SAMPLE_INTERVAL_MS` | sampling interval | `1000` |

Analytics thresholds, retention, persistence interval and the cgroup test
prefix are configurable in the JSON file and partly at runtime via
`PUT /api/v1/settings`.

---

## Safety model

The application is a strongly constrained local prototype:

- binds to localhost by default;
- never executes arbitrary commands — only four fixed workload scripts with
  numeric parameters;
- refuses to manage PID 1/2, the monitor itself, and protected kernel/system
  process names;
- signal sending is restricted to an allow-list (`SIGTERM, SIGINT, SIGHUP,
  SIGKILL, SIGSTOP, SIGCONT, SIGUSR1, SIGUSR2`);
- destructive operations (`renice`, `signal`, cgroup delete) require
  `confirm=true` and are written to an audit log;
- cgroups management is limited to `lrm-test-*` groups directly under the
  configured root; deletion refuses groups containing foreign PIDs and moves the
  application's own PIDs out first;
- no secrets, no network calls, no data leaves the host.

---

## Research: monitoring overhead (actual measurements)

Reproduce with `python3 experiments/scripts/run_comparison.py`. Full datasets
are in [`experiments/results/`](experiments/results/), methodology in
[`docs/research-methodology.md`](docs/research-methodology.md).

Environment: Ubuntu 24.04.5, kernel 7.0.0-44, 12 CPUs, uid 1000,
`perf_event_paranoid=4`, `unprivileged_bpf_disabled=2`. Five interleaved
repeats; median reported; same deterministic workload per method.

**CPU-bound workload (3,000,000 float iterations)**

| Method | Median | Overhead vs baseline |
|---|---|---|
| baseline (no monitor) | 0.951 s | — |
| `/proc` polling @1 Hz | 0.954 s | **+0.3 %** (within noise) |
| `strace` | 0.991 s | **+4.2 %** |
| `perf stat` | unavailable | blocked by `perf_event_paranoid=4` |
| eBPF | unavailable | requires root/`CAP_BPF` |

**Syscall-bound workload (40,000 stat/open/read/close/getpid iterations)**

| Method | Median | Overhead vs baseline |
|---|---|---|
| baseline (no monitor) | 0.420 s | — |
| `/proc` polling @1 Hz | 0.810 s | **+92.9 %** |
| `strace` | 11.550 s | **+2650 %** |
| `perf stat` | unavailable | blocked by `perf_event_paranoid=4` |
| eBPF | unavailable | requires root/`CAP_BPF` |

Interpretation (not a universal ranking — the tools collect different things):

- Periodic `/proc` polling is cheap for CPU-bound workloads in this test, but
  its fixed cost becomes significant for short, syscall-heavy work because each
  scan reads every process and contends with the measured process.
- `strace` mode is extremely intrusive for syscall-heavy code and is unsuitable
  as a production monitor; it is useful for diagnosis.
- The CPU workload showed high run-to-run variance (std ≈ 0.19 s, some runs
  ≈0.5 s) due to frequency scaling / ambient load on the shared host; median
  comparisons are therefore used. The syscall baseline was stable
  (std ≈ 0.0005 s).
- eBPF and perf could not be measured here. The eBPF object and a libbpf loader
  were compiled and verified to fail with the correct permission error; running
  them requires root or appropriate capabilities.

Event-rate, detection-latency and lost-event metrics require a privileged eBPF
run and are specified but not measured in this environment (see
[`docs/experiment-results.md`](docs/experiment-results.md)).

---

## Known limitations

- eBPF loading, cgroup writes and perf require privileges unavailable on the
  test host; these paths are implemented and report precise errors.
- The SPA is served from the Go binary after `make build`; API and UI share one
  origin, so no CORS layer is needed.
- Sampling is 1 Hz; sub-second bursts are intentionally not resolved.
- Per-process CPU is normalised to one logical CPU (100% = one busy core).
- Disk IO is aggregated from `/proc/diskstats` with partitions de-duplicated;
  filesystem usage uses `statfs` on non-pseudo mounts.
- The comparison uses Python load generators, so absolute numbers apply to
  Python workloads, not to arbitrary native programs.
- No authentication: the prototype is a local, single-operator tool.

---

## Project layout

```
backend/            Go server (api, monitoring, process, analytics, resource, ebpf, storage, engine)
ebpf/               vmlinux.h, event.h, proc_events.bpf.c, reference libbpf loader.c, README
frontend/           React + TypeScript + Vite SPA
experiments/        workloads/, scripts/, results/, README
docs/               architecture, requirements, research methodology, results, implementation report
scripts/            bootstrap-libbpf.sh
Makefile            deps / ebpf / backend / frontend / build / run / test / loader
config.example.json
```

---

## Demo scenario (TZ §10)

1. `make build && make run`, open `http://127.0.0.1:8080`.
2. Dashboard shows real CPU/memory/disk/network and top processes.
3. Open **Experiments**, choose *CPU burn*, 1–2 workers, 30 s, start.
4. Watch CPU and per-core charts rise live.
5. The **Analytics** page emits a `high_cpu` / `process_high_cpu` finding with a
   recommendation after the sustain threshold.
6. Open **Processes**, sort by CPU, locate the `python3 ... cpu_burn.py` process.
7. Open its details, renice it (confirm), and see the verified new priority and
   the audit record on **Settings→Actions** / API `/actions`.
8. Stop/close; experiment results and CSV are available on the Experiments page.

---

## Testing

```bash
make test        # go test ./... (unit tests for calculations, rules, storage, cgroups)
cd backend && go vet ./...
cd frontend && npx tsc --noEmit && npm run build
```

See [`docs/implementation-report.md`](docs/implementation-report.md) for the
verification log and [`docs/experiment-results.md`](docs/experiment-results.md)
for measured results.
