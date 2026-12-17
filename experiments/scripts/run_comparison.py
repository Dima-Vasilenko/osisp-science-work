#!/usr/bin/env python3
"""Reproducible monitoring-overhead comparison.

Runs deterministic benchmarks under several monitoring regimes and records only
actual measurements:

  baseline   - no monitoring
  proc-poll  - periodic /proc polling (proc_poll.py, 1 s interval)
  strace     - syscall tracing with strace
  perf       - perf stat (recorded only if the kernel permits it)
  ebpf       - reported as unavailable unless run as root with CAP_BPF

Two workloads are used because monitoring affects them differently:
  cpu      - pure floating-point loop (little syscall activity)
  syscall  - stat/open/read/close/getpid loop (syscall heavy)

Results are written to experiments/results/. Nothing is simulated: methods that
cannot run in the current environment are recorded with an explicit reason.

Usage:
  python3 experiments/scripts/run_comparison.py \
      [--repeats R] [--cpu-iterations N] [--syscall-iterations N]
"""
import argparse
import csv
import os
import platform
import re
import shutil
import statistics
import subprocess
import sys
import time
from datetime import datetime, timezone

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.abspath(os.path.join(HERE, "..", ".."))
RESULTS = os.path.join(ROOT, "experiments", "results")
WORKLOADS_DIR = os.path.join(ROOT, "experiments", "workloads")
POLLER = os.path.join(HERE, "proc_poll.py")

ELAPSED_RE = re.compile(r"elapsed=([0-9.]+)")
CHECKSUM_RE = re.compile(r"checksum=([-0-9.]+)")
METHODS = ["baseline", "proc-poll", "strace", "perf", "ebpf"]


def run_benchmark_plain(bench: str, iterations: int) -> tuple[float, str]:
    out = subprocess.run(
        [sys.executable, bench, "--iterations", str(iterations)],
        capture_output=True,
        text=True,
        check=True,
    )
    m = ELAPSED_RE.search(out.stdout)
    c = CHECKSUM_RE.search(out.stdout)
    if not m:
        raise RuntimeError(f"could not parse benchmark output: {out.stdout!r}")
    return float(m.group(1)), c.group(1) if c else ""


def run_benchmark_proc_poll(bench: str, iterations: int) -> tuple[float, str]:
    poller = subprocess.Popen(
        [sys.executable, POLLER, "--duration", "600", "--interval", "1.0"],
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
    )
    time.sleep(1.2)  # let the poller establish its cadence
    try:
        return run_benchmark_plain(bench, iterations)
    finally:
        poller.terminate()
        try:
            poller.wait(timeout=5)
        except subprocess.TimeoutExpired:
            poller.kill()


def run_benchmark_strace(bench: str, iterations: int) -> tuple[float, str, str]:
    trace_out = os.path.join(RESULTS, "_strace_summary.txt")
    cmd = ["strace", "-f", "-qq", "-c", "-o", trace_out, sys.executable, bench, "--iterations", str(iterations)]
    t0 = time.perf_counter()
    out = subprocess.run(cmd, capture_output=True, text=True)
    wall = time.perf_counter() - t0
    if out.returncode != 0:
        return 0.0, "", (out.stderr.strip() or "strace failed")
    m = ELAPSED_RE.search(out.stdout)
    c = CHECKSUM_RE.search(out.stdout)
    elapsed = float(m.group(1)) if m else wall
    return elapsed, (c.group(1) if c else ""), ""


def run_benchmark_perf(bench: str, iterations: int) -> tuple[float, str, str]:
    perf_out = os.path.join(RESULTS, "_perf_stat.txt")
    cmd = ["perf", "stat", "-e", "task-clock", "-o", perf_out, sys.executable, bench, "--iterations", str(iterations)]
    out = subprocess.run(cmd, capture_output=True, text=True)
    if out.returncode != 0:
        lines = [ln.strip() for ln in out.stderr.splitlines() if ln.strip()]
        reason = next(
            (ln for ln in lines if "No supported events" in ln or "Access to performance" in ln),
            lines[-1] if lines else "perf failed",
        )
        return 0.0, "", reason
    m = ELAPSED_RE.search(out.stdout)
    c = CHECKSUM_RE.search(out.stdout)
    elapsed = float(m.group(1)) if m else 0.0
    return elapsed, (c.group(1) if c else ""), ""


def read_sysctl(name: str) -> str:
    try:
        with open(f"/proc/sys/{name}") as f:
            return f.read().strip()
    except OSError:
        return ""


def read_pretty_name() -> str:
    try:
        with open("/etc/os-release") as f:
            for line in f:
                if line.startswith("PRETTY_NAME="):
                    return line.split("=", 1)[1].strip().strip('"')
    except OSError:
        pass
    return platform.platform()


def environment() -> dict:
    return {
        "timestamp": datetime.now(timezone.utc).isoformat(),
        "kernel": platform.release(),
        "distro": read_pretty_name(),
        "cpu_count": os.cpu_count(),
        "python": platform.python_version(),
        "euid": os.geteuid(),
        "strace_available": shutil.which("strace") is not None,
        "perf_available": shutil.which("perf") is not None,
        "perf_event_paranoid": read_sysctl("kernel/perf_event_paranoid"),
        "unprivileged_bpf_disabled": read_sysctl("kernel/unprivileged_bpf_disabled"),
    }


def run_workload(workload: str, bench: str, iterations: int, repeats: int, env: dict) -> tuple[list[dict], dict]:
    """Measure every method in round-robin order.

    Interleaving controls for slow drift (CPU frequency scaling, cache warming):
    each repeat runs all methods once, so drift is spread across methods instead
    of biasing whichever method happened to run first.
    """
    rows: list[dict] = []
    states: dict[str, dict] = {}

    for method in METHODS:
        status, reason = "ok", ""
        if method == "ebpf":
            if env["euid"] != 0:
                status = "unavailable"
                reason = "requires root/CAP_BPF; unprivileged_bpf_disabled blocks loading"
            else:
                status, reason = "not_automated", "run ebpf/lrm-ebpf-loader under root separately"
        elif method == "perf" and not env["perf_available"]:
            status, reason = "unavailable", "perf binary not found"
        states[method] = {"status": status, "reason": reason, "samples": [], "checksums": []}

    for r in range(repeats):
        for method in METHODS:
            st = states[method]
            if st["status"] != "ok":
                continue
            try:
                if method == "baseline":
                    elapsed, chk = run_benchmark_plain(bench, iterations)
                elif method == "proc-poll":
                    elapsed, chk = run_benchmark_proc_poll(bench, iterations)
                elif method == "strace":
                    elapsed, chk, err = run_benchmark_strace(bench, iterations)
                    if err:
                        st["status"], st["reason"] = "unavailable", err
                        continue
                elif method == "perf":
                    elapsed, chk, err = run_benchmark_perf(bench, iterations)
                    if err:
                        st["status"], st["reason"] = "unavailable", err
                        continue
                else:
                    continue
                st["samples"].append(elapsed)
                st["checksums"].append(chk)
                rows.append(
                    {
                        "workload": workload,
                        "method": method,
                        "run": r + 1,
                        "elapsed_sec": f"{elapsed:.6f}",
                        "checksum": chk,
                        "iterations": iterations,
                        "status": "ok",
                        "reason": "",
                    }
                )
            except Exception as exc:  # noqa: BLE001
                st["status"], st["reason"] = "error", str(exc)

    summary: dict[str, dict] = {}
    for method in METHODS:
        st = states[method]
        if st["status"] != "ok":
            summary[method] = {"status": st["status"], "reason": st["reason"]}
            rows.append(
                {
                    "workload": workload,
                    "method": method,
                    "run": 0,
                    "elapsed_sec": "",
                    "checksum": "",
                    "iterations": iterations,
                    "status": st["status"],
                    "reason": st["reason"],
                }
            )
            print(f"  {method:<10} {st['status']}: {st['reason']}")
            continue
        samples = st["samples"]
        mean = statistics.mean(samples)
        median = statistics.median(samples)
        std = statistics.pstdev(samples) if len(samples) > 1 else 0.0
        summary[method] = {"status": "ok", "mean": mean, "median": median, "std": std, "samples": samples}
        print(f"  {method:<10} mean={mean:.4f}s median={median:.4f}s std={std:.4f}s n={len(samples)}")
        if len(set(st["checksums"])) > 1:
            print(f"    WARNING: checksum variation for {method}: {set(st['checksums'])}")

    return rows, summary


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--repeats", type=int, default=5)
    ap.add_argument("--cpu-iterations", type=int, default=3_000_000)
    ap.add_argument("--syscall-iterations", type=int, default=40_000)
    args = ap.parse_args()

    os.makedirs(RESULTS, exist_ok=True)
    stamp = datetime.now().strftime("%Y%m%d-%H%M%S")
    raw_path = os.path.join(RESULTS, f"comparison-{stamp}.csv")
    summary_path = os.path.join(RESULTS, f"summary-{stamp}.csv")
    env = environment()

    workloads = [
        ("cpu", os.path.join(WORKLOADS_DIR, "cpu_bench.py"), args.cpu_iterations),
        ("syscall", os.path.join(WORKLOADS_DIR, "syscall_bench.py"), args.syscall_iterations),
    ]

    print(f"Environment: {env['distro']} kernel {env['kernel']} cpus={env['cpu_count']} euid={env['euid']}")
    print(f"Repeats per method: {args.repeats}\n")

    all_rows: list[dict] = []
    summaries: dict[str, dict] = {}
    for workload, bench, iterations in workloads:
        print(f"Workload: {workload} ({iterations} iterations)")
        try:
            # Ramp CPU frequency and warm caches; these runs are not measured.
            for _ in range(max(3, args.repeats)):
                run_benchmark_plain(bench, iterations)
        except Exception as exc:  # noqa: BLE001
            print(f"  warmup failed: {exc}")
        rows, summary = run_workload(workload, bench, iterations, args.repeats, env)
        all_rows.extend(rows)
        summaries[workload] = summary
        print()

    with open(summary_path, "w", newline="") as f:
        w = csv.writer(f)
        w.writerow(
            ["workload", "method", "status", "mean_sec", "median_sec", "std_sec",
             "overhead_median_percent_vs_baseline", "samples", "reason"]
        )
        for workload, _, _ in workloads:
            summary = summaries[workload]
            base = summary.get("baseline", {})
            for method in METHODS:
                s = summary.get(method, {"status": "missing"})
                if s.get("status") == "ok" and base.get("status") == "ok":
                    overhead = (s["median"] / base["median"] - 1.0) * 100.0
                    w.writerow(
                        [workload, method, "ok", f"{s['mean']:.6f}", f"{s['median']:.6f}", f"{s['std']:.6f}",
                         f"{overhead:.2f}", len(s["samples"]), ""]
                    )
                else:
                    w.writerow([workload, method, s.get("status", "missing"), "", "", "", "", 0, s.get("reason", "")])

    with open(raw_path, "w", newline="") as f:
        w = csv.DictWriter(
            f, fieldnames=["workload", "method", "run", "elapsed_sec", "checksum", "iterations", "status", "reason"]
        )
        w.writeheader()
        w.writerows(all_rows)

    env_path = os.path.join(RESULTS, f"environment-{stamp}.csv")
    with open(env_path, "w", newline="") as f:
        w = csv.writer(f)
        w.writerow(env.keys())
        w.writerow(env.values())

    print(f"Raw results:     {raw_path}")
    print(f"Summary results: {summary_path}")
    print(f"Environment:     {env_path}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
