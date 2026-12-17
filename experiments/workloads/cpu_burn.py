#!/usr/bin/env python3
"""CPU load generator.

Spawns --workers busy-loop processes for --duration seconds. Each worker performs
floating point math in a tight loop (real CPU work, no sleeps).
"""
import argparse
import math
import multiprocessing as mp
import os
import sys
import time


def worker(stop_at: float) -> None:
    x = 0.0
    i = 0
    while time.monotonic() < stop_at:
        # Tight numeric loop; rely on CPU, not IO.
        x += math.sqrt(i % 100000 + 1.0) * math.sin(i * 0.0001)
        i += 1
        if i % 50000 == 0:
            x = 0.0  # avoid unbounded growth
    _ = x


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--duration", type=int, default=30)
    ap.add_argument("--workers", type=int, default=1)
    args = ap.parse_args()

    workers = max(1, args.workers)
    stop_at = time.monotonic() + args.duration
    print(f"cpu_burn: workers={workers} duration={args.duration}s pid={os.getpid()}", file=sys.stderr, flush=True)

    procs = [mp.Process(target=worker, args=(stop_at,)) for _ in range(workers)]
    for p in procs:
        p.start()
    try:
        for p in procs:
            p.join()
    except KeyboardInterrupt:
        for p in procs:
            p.terminate()
    print("cpu_burn: done", file=sys.stderr, flush=True)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
