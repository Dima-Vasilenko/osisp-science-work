# eBPF component

Real C eBPF program for process lifecycle telemetry, shared by the Go backend
and a reference libbpf loader.

## Files

| File | Purpose |
|---|---|
| `include/vmlinux.h` | kernel type definitions generated from BTF (`bpftool btf dump ... format c`) for CO-RE |
| `include/event.h` | shared event ABI between kernel and user space |
| `src/proc_events.bpf.c` | raw tracepoints `sched_process_exec`, `sched_process_fork`, `sched_process_exit`; ring buffer `events`; per-CPU `lost_events` |
| `src/loader.c` | reference user-space loader built directly on libbpf |
| `proc_events.bpf.o` | compiled CO-RE object (built by `make ebpf`) |

## Event ABI

```c
struct event {
    __u64 timestamp_ns;
    __u32 pid;       /* task pid (for exit: the exiting task) */
    __u32 ppid;
    __u32 tgid;
    __u8  type;      /* 1 = exec, 2 = fork, 3 = exit */
    __s32 exit_code; /* exit only */
    char  comm[16];
};
```

`lost_events` is a per-CPU array incremented when `bpf_ringbuf_reserve` fails.

## Build

```bash
make deps     # local libbpf/elf headers (no root); or install libbpf-dev libelf-dev
make ebpf     # clang -target bpf -O2 -g -D__TARGET_ARCH_x86 -Iebpf/include -Ithird_party/sysroot/usr/include
make loader   # gcc ... libbpf.a libelf.a -lz -l:libzstd.so.1 -> bin/lrm-ebpf-loader
make vmlinux  # regenerate vmlinux.h with bpftool (optional)
```

The compile emits warnings about empty declarations inside the generated
`vmlinux.h`; they are harmless.

## Run

The Go backend loads the object automatically when permissions allow and
reports `available`/`reason` via `GET /api/v1/ebpf/status`. Alternatively:

```bash
sudo ./bin/lrm-ebpf-loader ./ebpf/proc_events.bpf.o
```

On an unprivileged host (uid 1000, `unprivileged_bpf_disabled=2`, no
`CAP_BPF`) the loader fails with `Operation not permitted`; the application
reports:

> eBPF requires root/CAP_BPF: running as uid 1000 and unprivileged_bpf_disabled=2
> (set 2 means disabled permanently)

This is expected and is not simulated. On a privileged host the same object and
collector attach and stream events.

## Verify under root

```bash
# Terminal 1: start the server as root (or with CAP_BPF + CAP_PERFMON)
sudo ./bin/lrm-server

# Terminal 2: generate lifecycle events
python3 experiments/workloads/fork_storm.py --duration 15 --rate 25

# Inspect
curl -s localhost:8080/api/v1/ebpf/status | jq
curl -s 'localhost:8080/api/v1/events?limit=20' | jq
```

Expect a mix of `exec`, `fork`, `exit`; `lostEvents` should stay 0 at this
rate. Events are lifecycle telemetry, not performance measurements.
