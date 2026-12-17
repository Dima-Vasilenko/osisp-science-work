# Research Methodology

## 1. Questions

1. What is the runtime overhead of common Linux monitoring approaches on an
   identical workload?
2. Is periodic `/proc` polling sufficient for aggregate CPU/memory gauges?
3. For which workloads does syscall tracing / event collection become
   expensive?
4. What privileged capabilities do eBPF and `perf` require, and how should a
   tool behave when they are missing?
5. Can `/proc`, `/sys`, eBPF and cgroups v2 be combined into one usable tool
   without compromising safety?

## 2. Hypotheses (to be tested, not assumed)

- **H1.** For aggregate CPU/memory, 1 Hz `/proc` polling is cheap and adequate.
- **H2.** eBPF gives a better event model for process lifecycle than polling
  `/proc` (event-driven vs. sampling).
- **H3.** eBPF provides extra behavioural detail but requires more privileges
  and implementation effort.
- **H4.** Combining `/proc`, `/sys`, eBPF and cgroups v2 yields a more capable
  tool than any single mechanism.

H2/H3 cannot be fully quantified on the test host because eBPF cannot be loaded
(see limitations); the implementation and failure behaviour are still verified.

## 3. Design

**Workloads (deterministic, fixed instruction counts):**

- `experiments/workloads/cpu_bench.py` — floating-point loop, 3,000,000
  iterations; negligible syscall activity.
- `experiments/workloads/syscall_bench.py` — 40,000 iterations of
  `stat` + `open` + `read` + `close` + `getpid` on a stable file; syscall-heavy.

Both print an elapsed time and a checksum, so the same work is confirmed under
every method.

**Monitoring methods:**

| Method | How it runs |
|---|---|
| baseline | benchmark alone |
| proc-poll | benchmark while `proc_poll.py` reads `/proc/stat` and every `/proc/<pid>/{stat,status}` at 1 Hz |
| strace | benchmark under `strace -f -qq -c -o <file>` |
| perf | benchmark under `perf stat -e task-clock` (if permitted) |
| ebpf | not automated; requires root and a privileged run of the loader |

**Controls:**

- Interleaved (round-robin) execution: each repeat runs every method once, so
  slow drift (CPU frequency scaling, cache warming, ambient load) is distributed
  across methods instead of biasing the first one measured.
- Warm-up: several unmeasured benchmark runs per workload before sampling.
- Five repeats per method; report **median** (robust to outliers) plus mean and
  population standard deviation. Raw per-run data is kept.
- Same deterministic workload and iteration count for all methods within a
  workload.
- Checksum equality is asserted; any variation is reported.
- Only measurements actually performed are recorded. Unavailable methods are
  written with a reason, not estimated.

**Environment recorded** (`environment-*.csv`): timestamp, kernel, distro, CPU
count, Python version, euid, tool availability, `perf_event_paranoid`,
`unprivileged_bpf_disabled`.

## 4. Procedure

```bash
# Optional: validate build and tests first
make test && make build

# Overhead comparison (writes files under experiments/results/)
python3 experiments/scripts/run_comparison.py

# Backend-driven scenarios (server must be running)
make run
experiments/scripts/run_backend_experiment.sh cpu    20 '{"workers":2}'
experiments/scripts/run_backend_experiment.sh memory 20 '{"mb":256,"mbPerSec":32}'
experiments/scripts/run_backend_experiment.sh io     15 '{"mb":64}'
experiments/scripts/run_backend_experiment.sh fork   15 '{"rate":25}'
```

Available knobs: `--repeats`, `--cpu-iterations`, `--syscall-iterations`.
Server-side experiments record real 1 Hz samples and a `proc-poll` summary
(`cpu_avg/max`, `mem_avg/max`, peak disk/network, sample count) and can be
exported to CSV.

## 5. Metrics

- Wall-clock elapsed time of the workload (primary overhead metric; includes
  scheduling delays experienced by the process).
- Mean, median, standard deviation across repeats.
- Relative overhead vs. baseline median (`(median_method / median_baseline − 1)
  × 100`).
- For backend experiments: CPU/memory averages and peaks, peak disk/network
  throughput, sample count.

Specified but not measurable on the unprivileged host: eBPF event count, event
rate, detection latency, lost events, bytes delivered. The eBPF module exposes
`eventsTotal`/`lostEvents` and would supply these under root.

## 6. Threats to validity

- **Shared host.** Other processes and CPU frequency scaling introduce noise,
  visible as a large standard deviation on the CPU workload. Interleaving and
  medians reduce but do not eliminate this.
- **Python workloads.** Absolute times reflect Python; conclusions about
  relative overhead are the intended output.
- **1 Hz alignment.** A short syscall run may or may not overlap a polling
  scan, producing bimodal `/proc` overhead. This is reported via raw data and
  median, not hidden by averaging.
- **Privileges.** eBPF and perf results are absent, not zero; conclusions about
  them rely on implementation verification and documented capability checks.
- **Different data types.** Polling, tracing and event collection observe
  different things; this is an overhead comparison, not a universal ranking.

## 7. Reproducibility checklist

- Kernel, distro, CPU count, tool versions and security sysctls recorded.
- Deterministic iteration counts and checksums.
- Fixed scripts in `experiments/workloads/`.
- Raw (`comparison-*.csv`) and summary (`summary-*.csv`) outputs preserved in
  `experiments/results/`, with environment sidecar.
- Procedure and commands in this document and `experiments/README.md`.
