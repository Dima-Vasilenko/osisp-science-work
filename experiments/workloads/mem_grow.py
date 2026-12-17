#!/usr/bin/env python3
"""Gradual memory growth generator.

Allocates memory at approximately --rate MiB per second until --mb MiB is
reached, touches every page, and holds the allocation for the rest of
--duration. Intended to trigger the process_memory_growth analytics rule.
"""
import argparse
import os
import sys
import time

MIB = 1024 * 1024


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--duration", type=int, default=30)
    ap.add_argument("--mb", type=int, default=256)
    ap.add_argument("--rate", type=float, default=32.0, help="MiB per second")
    args = ap.parse_args()

    target = max(1, args.mb) * MIB
    chunk = max(1, int(args.rate * MIB / 4))
    alloc: list[bytearray] = []
    allocated = 0
    start = time.monotonic()
    end = start + args.duration
    next_touch = start

    print(
        f"mem_grow: pid={os.getpid()} target={args.mb}MiB rate={args.rate}MiB/s duration={args.duration}s",
        file=sys.stderr,
        flush=True,
    )

    while allocated < target and time.monotonic() < end:
        buf = bytearray(chunk)
        # Touch pages so RSS increases (bytearray zeroing may be lazy otherwise).
        for i in range(0, len(buf), 4096):
            buf[i] = 1
        alloc.append(buf)
        allocated += chunk
        now = time.monotonic()
        if now >= next_touch:
            print(f"mem_grow: allocated {allocated // MIB} MiB", file=sys.stderr, flush=True)
            next_touch = now + 5
        time.sleep(0.25)

    print(f"mem_grow: holding {allocated // MIB} MiB", file=sys.stderr, flush=True)
    while time.monotonic() < end:
        time.sleep(0.5)

    # Release and exit.
    alloc.clear()
    print("mem_grow: done", file=sys.stderr, flush=True)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
