#!/usr/bin/env python3
"""Short-lived process generator.

Spawns --rate short-lived child processes per second for --duration seconds.
This creates real fork/exec/exit kernel events, which is useful for exercising
event-based monitoring (eBPF tracepoints) and for comparing it with polling of
/proc.
"""
import argparse
import subprocess
import sys
import time


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--duration", type=int, default=15)
    ap.add_argument("--rate", type=int, default=20, help="child processes per second")
    ap.add_argument("--cmd", default="/bin/true", help="command to execute")
    args = ap.parse_args()

    rate = max(1, args.rate)
    per_tick = rate / 10.0  # spawn over 10 ticks per second
    end = time.monotonic() + args.duration
    spawned = 0
    print(f"fork_storm: pid={sys.argv[0]} rate={rate}/s duration={args.duration}s", file=sys.stderr, flush=True)

    while time.monotonic() < end:
        for _ in range(max(1, int(per_tick))):
            try:
                subprocess.run([args.cmd], check=False, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
                spawned += 1
            except OSError as exc:
                print(f"fork_storm: {exc}", file=sys.stderr, flush=True)
                break
        time.sleep(0.1)

    print(f"fork_storm: done spawned={spawned}", file=sys.stderr, flush=True)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
