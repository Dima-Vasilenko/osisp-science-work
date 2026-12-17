#!/usr/bin/env python3
"""Disk IO generator.

Repeatedly writes and reads --mb MiB chunks to a temporary file for --duration
seconds, producing real block-device IO visible in /proc/diskstats.
"""
import argparse
import os
import sys
import tempfile
import time

MIB = 1024 * 1024


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--duration", type=int, default=30)
    ap.add_argument("--mb", type=int, default=64, help="chunk size in MiB per iteration")
    ap.add_argument("--dir", default=None, help="directory for the temp file")
    args = ap.parse_args()

    chunk = max(1, args.mb) * MIB
    block = bytes(chunk) if chunk <= 64 * MIB else b"\x00" * (64 * MIB)
    fd, path = tempfile.mkstemp(prefix="lrm-io-", dir=args.dir)
    os.close(fd)
    end = time.monotonic() + args.duration
    iterations = 0
    total = 0

    print(f"io_burn: pid={os.getpid()} file={path} chunk={args.mb}MiB duration={args.duration}s", file=sys.stderr, flush=True)
    try:
        while time.monotonic() < end:
            with open(path, "wb") as f:
                written = 0
                while written < chunk:
                    n = f.write(block)
                    if not n:
                        break
                    written += n
                f.flush()
                os.fsync(f.fileno())
            with open(path, "rb") as f:
                while f.read(8 * MIB):
                    pass
            total += chunk
            iterations += 1
            if iterations % 5 == 0:
                print(f"io_burn: iterations={iterations} total={total // MIB} MiB", file=sys.stderr, flush=True)
    finally:
        try:
            os.unlink(path)
        except OSError:
            pass
    print(f"io_burn: done iterations={iterations}", file=sys.stderr, flush=True)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
