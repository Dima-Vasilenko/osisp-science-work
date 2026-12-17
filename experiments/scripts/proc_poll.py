#!/usr/bin/env python3
"""Minimal /proc poller used as the "periodic polling" monitoring method.

Reads /proc/stat and per-process /proc/<pid>/stat + /proc/<pid>/status at a
fixed interval, mirroring what a polling-based monitor does. Prints how many
full scans it completed. Runs until --duration elapses or it is terminated.
"""
import argparse
import os
import sys
import time


def scan() -> int:
    with open("/proc/stat", "rb") as f:
        f.read()
    count = 0
    for name in os.listdir("/proc"):
        if not name.isdigit():
            continue
        base = f"/proc/{name}"
        try:
            with open(base + "/stat", "rb") as f:
                f.read()
            with open(base + "/status", "rb") as f:
                f.read()
            count += 1
        except (FileNotFoundError, ProcessLookupError, PermissionError):
            # Process exited mid-scan or is not readable.
            continue
    return count


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--duration", type=float, default=60)
    ap.add_argument("--interval", type=float, default=1.0)
    args = ap.parse_args()

    end = time.monotonic() + args.duration
    scans = 0
    processes = 0
    while time.monotonic() < end:
        try:
            processes += scan()
            scans += 1
        except Exception as exc:  # noqa: BLE001
            print(f"proc_poll: scan error: {exc}", file=sys.stderr, flush=True)
        time.sleep(args.interval)
    print(f"proc_poll: scans={scans} process_reads={processes}", file=sys.stderr, flush=True)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
