#!/usr/bin/env python3
"""Deterministic syscall-heavy benchmark.

Performs a fixed number of iterations, each making several real syscalls
(stat + open + read + close + getpid) on a stable file. Unlike a pure CPU loop,
this exposes the cost that syscall tracing (strace), perf and event-based
monitoring impose on syscall-heavy workloads.
"""
import argparse
import os
import time

TARGET = "/etc/hostname"


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--iterations", type=int, default=50_000)
    args = ap.parse_args()

    checksum = 0
    start = time.perf_counter()
    for _ in range(args.iterations):
        os.stat(TARGET)
        with open(TARGET, "rb") as f:
            checksum += len(f.read())
        os.getpid()
    elapsed = time.perf_counter() - start
    print(f"checksum={checksum} iterations={args.iterations} elapsed={elapsed:.6f}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
