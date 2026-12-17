# Experiments

Reproducible workloads, drivers and recorded results.

## Layout

```
experiments/
  workloads/     fixed load generators (no arbitrary commands)
    cpu_burn.py      --duration --workers        busy-loop CPU workers
    mem_grow.py      --duration --mb --rate      gradual RSS growth, then hold
    io_burn.py       --duration --mb --dir       write/fsync temp file in chunks
    fork_storm.py    --duration --rate --cmd     short-lived process storm
    cpu_bench.py     --iterations                deterministic float benchmark
    syscall_bench.py --iterations                deterministic syscall benchmark
  scripts/
    proc_poll.py          1 Hz /proc scanner used as the polling method
    run_comparison.py     baseline vs proc-poll vs strace vs perf vs eBPF
    run_backend_experiment.sh   drive a workload through the REST API + export CSV
  results/      raw/summary/environment CSVs and exported backend samples
```

## Run workloads through the app

Start the server (`make run`, default `http://127.0.0.1:8080`) and either use the
**Experiments** page or:

```bash
experiments/scripts/run_backend_experiment.sh cpu    20 '{"workers":2}'
experiments/scripts/run_backend_experiment.sh memory 20 '{"mb":256,"mbPerSec":32}'
experiments/scripts/run_backend_experiment.sh io     15 '{"mb":64}'
experiments/scripts/run_backend_experiment.sh fork   15 '{"rate":25}'
```

Each run records 1 Hz samples, a `proc-poll` summary and a CSV under
`experiments/results/backend-experiment-*.csv`.

## Overhead comparison

```bash
python3 experiments/scripts/run_comparison.py
# options: --repeats 5 --cpu-iterations 3000000 --syscall-iterations 40000
```

Outputs (timestamped):

- `comparison-*.csv` — one row per run (workload, method, elapsed, checksum).
- `summary-*.csv` — mean/median/std and median-based overhead vs baseline.
- `environment-*.csv` — kernel, distro, CPUs, Python, euid, tool availability,
  `perf_event_paranoid`, `unprivileged_bpf_disabled`.

Methods that cannot run are written with `status=unavailable` and the exact
reason; they are never assigned invented numbers. See
`docs/research-methodology.md` and `docs/experiment-results.md`.

## Recorded results

`results/summary-20261210-213413.csv` (Ubuntu 24.04.5, kernel 7.0.0-44,
12 CPUs, uid 1000):

| Workload | Baseline median | proc-poll | strace |
|---|---|---|---|
| CPU-bound | 0.951 s | +0.31 % | +4.17 % |
| syscall-bound | 0.420 s | +92.90 % | +2650 % |

`perf` and eBPF rows are marked unavailable (`perf_event_paranoid=4`,
`unprivileged_bpf_disabled=2`). Notes on variance and 1 Hz alignment are in the
results document.

## Notes

- Workloads are local, bounded and killable; experiments are single-flight and
  time-limited by the engine.
- The comparison is about overhead under a specific workload, not a universal
  ranking of tools.
- Event-rate/latency/lost-event metrics require a privileged eBPF run; the
  collector exposes counters for that case.
