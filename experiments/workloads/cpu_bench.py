#!/usr/bin/env python3
"""Deterministic single-process CPU benchmark.

Performs a fixed number of floating-point iterations and prints the elapsed time
and a checksum. Used to measure monitoring overhead: the same fixed work is run
with and without different monitoring mechanisms active.
"""
import argparse
import math
import time


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--iterations", type=int, default=2_000_000)
    args = ap.parse_args()

    start = time.perf_counter()
    acc = 0.0
    for i in range(args.iterations):
        acc += math.sqrt((i & 0xFFFF) + 1.0) * math.sin(i * 0.00001)
        if acc > 1e6:
            acc = 0.0
    elapsed = time.perf_counter() - start
    # Stable output for parsing.
    print(f"checksum={acc:.6f} iterations={args.iterations} elapsed={elapsed:.6f}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
