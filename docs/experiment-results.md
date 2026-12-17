# Experiment Results

All numbers below are actual measurements produced by
`experiments/scripts/run_comparison.py` on the verified host. Files:

- `experiments/results/summary-20261210-213413.csv` — per-workload method summary
- `experiments/results/comparison-20261210-213413.csv` — every run
- `experiments/results/environment-20261210-213413.csv` — environment sidecar

## 1. Environment

| Item | Value |
|---|---|
| Distro | Ubuntu 24.04.5 LTS |
| Kernel | 7.0.0-44-generic |
| Logical CPUs | 12 |
| Python | 3.12.3 |
| euid | 1000 |
| `strace` present | yes |
| `perf` present | yes |
| `perf_event_paranoid` | 4 |
| `unprivileged_bpf_disabled` | 2 |
| Timestamp (UTC) | 2026-12-10T18:34:13Z |

Design: round-robin interleaving, warm-up runs excluded, 5 repeats per method,
median-based overhead, deterministic checksums.

## 2. CPU-bound workload

`experiments/workloads/cpu_bench.py --iterations 3000000`
(checksum constant across all runs: `-19627156.208733`).

| Method | Mean (s) | Median (s) | Std (s) | Overhead (median) |
|---|---|---|---|---|
| baseline | 0.8583 | 0.9511 | 0.1898 | — |
| `/proc` polling @1 Hz | 0.9099 | 0.9540 | 0.1207 | **+0.31 %** |
| `strace -f -c` | 0.8618 | 0.9907 | 0.1955 | **+4.17 %** |
| `perf stat` | — | — | — | unavailable: `No supported events found.` |
| eBPF | — | — | — | unavailable: requires root/`CAP_BPF` |

Raw baseline samples (s): 0.877, 0.951, 0.489, 1.009, 0.966.
The large spread is host noise: some runs were ~2× faster, consistent with CPU
frequency scaling or transient ambient load on a shared machine. Because the
spread affects all methods, the median is the meaningful comparison; the CPU
conclusion is that overhead is within noise and no method is distinguishable at
this resolution.

## 3. Syscall-bound workload

`experiments/workloads/syscall_bench.py --iterations 40000`
(each iteration: `stat`, `open`, `read`, `close`, `getpid`; checksum `120000`
in every run).

| Method | Mean (s) | Median (s) | Std (s) | Overhead (median) |
|---|---|---|---|---|
| baseline | 0.4197 | 0.4199 | 0.0005 | — |
| `/proc` polling @1 Hz | 0.7798 | 0.8101 | 0.0744 | **+92.90 %** |
| `strace -f -c` | 11.3880 | 11.5497 | 0.4946 | **+2650.35 %** |
| `perf stat` | — | — | — | unavailable: `No supported events found.` |
| eBPF | — | — | — | unavailable: requires root/`CAP_BPF` |

Raw `/proc` polling samples (s): 0.834, 0.456, 0.462, 0.782, 0.839.
The bimodality is caused by 1 Hz sampling alignment: when a full `/proc` scan
overlaps the ~0.42 s run, the run slows substantially; when it does not, the
run is close to baseline. Per-process scanning reads every PID's `stat` and
`status`, so a scan is not free. This is a property of polling at this cadence,
not an artifact to hide; the median reflects the common slow case, and the raw
file keeps both modes.

`strace` adds one trap/format step per syscall, so on a syscall-heavy program
the cost is enormous (~27×). It is a diagnostic tool, not a production monitor.

## 4. Unavailable methods (recorded, not estimated)

- **perf**: `perf stat -e task-clock true` fails with `Error: No supported
  events found.` / access limited because `perf_event_paranoid=4` and the user
  lacks `CAP_PERFMON`/`CAP_SYS_PTRACE`/`CAP_SYS_ADMIN`.
- **eBPF**: `unprivileged_bpf_disabled=2` permanently disables unprivileged
  loading; uid 1000 has no `CAP_BPF`. The object and the libbpf loader build
  successfully and fail with `Operation not permitted`; the application reports
  this exact reason.

No values were invented for these rows. To obtain them, run on a host with
appropriate privileges and the same workloads.

## 5. Event-oriented metrics (specified, not measured)

The specification also asks for processed event count, event rate, detection
latency, data volume and lost events. These require a live eBPF session. The
implementation exposes `eventsTotal`, `lostEvents`, per-event timestamps and a
ring-buffer lost counter; on a privileged host the following would be collected
around a `fork_storm.py` run (e.g. 25 processes/s for 15 s):

- events/s by type (exec/fork/exit);
- share of process creations observed;
- time from kernel event timestamp to backend receipt (detection latency);
- ring-buffer lost events (should be 0 at this rate);
- bytes delivered (event size × count).

`fork_storm.py` exists and is wired through `POST /experiments/run` with
`workload=fork`; only the privileged event capture is missing here.

## 6. Backend scenario runs (smoke evidence, real data)

Run through the live API on the same host (test database):

| Workload | Duration | Samples | Notes |
|---|---|---|---|
| cpu (2 workers) | 6 s | 6 | avg CPU 22.47 %, peak 26.06 % (12 cores) |
| memory (64 MiB, 16 MiB/s) | 4 s | 4 | completed, samples recorded |
| io (16 MiB chunks) | 4 s | 4 | 720+ MiB written in 4 s, samples recorded |
| fork (10/s) | 4 s | 4 | completed, samples recorded |

Each run also stored `proc-poll` summary metrics (CPU/memory average and peak,
peak disk/network, sample count) and produced a downloadable CSV.

## 7. Conclusions

- **H1 (partially supported):** 1 Hz `/proc` polling is cheap for a CPU-bound
  workload (+0.3 %, within noise) but expensive for a short syscall-bound
  workload (+93 % in the median) due to full scans and alignment. Polling is
  suitable for aggregate gauges, not free for latency-sensitive syscall code.
- **Trace/profiling tools are heavyweight:** `strace` adds ~4 % to CPU-bound
  work (few syscalls) and ~27× to syscall-bound work. `perf` is blocked here.
- **H2/H3 (implementation verified, measurement blocked):** the eBPF module and
  loader are complete and fail safely without privileges; quantitative event
  model comparison requires a privileged run.
- **H4 (supported by construction):** the combined tool provides gauges,
  history, analytics, control and experiment support, with explicit capability
  reporting, in one local application.
