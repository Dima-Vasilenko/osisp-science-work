// Process lifecycle tracing via raw tracepoints and a BPF ring buffer.
//
// Attaches to:
//   - sched_process_exec : a process replaced its image
//   - sched_process_fork : a process/thread was created
//   - sched_process_exit : a process/thread exited
//
// Events are emitted through a BPF_MAP_TYPE_RINGBUF map named "events".
// This program uses CO-RE (vmlinux.h + preserve_access_index) so the same
// object works across kernels that expose BTF.

#include "vmlinux.h"
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_core_read.h>
#include <bpf/bpf_tracing.h>
#include "../include/event.h"

struct {
	__uint(type, BPF_MAP_TYPE_RINGBUF);
	__uint(max_entries, 1 << 24); /* 16 MiB */
} events SEC(".maps");

/* Counts events dropped because the ring buffer was full (reserve failed). */
struct {
	__uint(type, BPF_MAP_TYPE_PERCPU_ARRAY);
	__uint(max_entries, 1);
	__type(key, __u32);
	__type(value, __u64);
} lost_events SEC(".maps");

static __always_inline void count_lost(void)
{
	__u32 key = 0;
	__u64 *v = bpf_map_lookup_elem(&lost_events, &key);
	if (v)
		__sync_fetch_and_add(v, 1);
}

static __always_inline void fill_common(struct lrm_event *e, __u32 pid,
					__u32 tgid, __u32 ppid, __u32 type)
{
	e->pid = pid;
	e->tgid = tgid;
	e->ppid = ppid;
	e->type = type;
	e->ts_ns = bpf_ktime_get_ns();
}

SEC("raw_tp/sched_process_exec")
int handle_exec(struct bpf_raw_tracepoint_args *ctx)
{
	struct lrm_event *e;
	struct task_struct *task;
	__u64 pt = bpf_get_current_pid_tgid();

	e = bpf_ringbuf_reserve(&events, sizeof(*e), 0);
	if (!e) {
		count_lost();
		return 0;
	}

	task = (struct task_struct *)bpf_get_current_task();
	fill_common(e, (__u32)(pt >> 32), (__u32)pt,
		    (__u32)BPF_CORE_READ(task, real_parent, pid), LRM_EV_EXEC);
	e->exit_code = 0;
	bpf_get_current_comm(&e->comm, sizeof(e->comm));

	bpf_ringbuf_submit(e, 0);
	return 0;
}

SEC("raw_tp/sched_process_fork")
int handle_fork(struct bpf_raw_tracepoint_args *ctx)
{
	struct lrm_event *e;
	struct task_struct *parent = (struct task_struct *)ctx->args[0];
	struct task_struct *child = (struct task_struct *)ctx->args[1];

	e = bpf_ringbuf_reserve(&events, sizeof(*e), 0);
	if (!e) {
		count_lost();
		return 0;
	}

	fill_common(e, (__u32)BPF_CORE_READ(child, pid),
		    (__u32)BPF_CORE_READ(child, tgid),
		    (__u32)BPF_CORE_READ(parent, pid), LRM_EV_FORK);
	e->exit_code = 0;
	BPF_CORE_READ_STR_INTO(&e->comm, child, comm);

	bpf_ringbuf_submit(e, 0);
	return 0;
}

SEC("raw_tp/sched_process_exit")
int handle_exit(struct bpf_raw_tracepoint_args *ctx)
{
	struct lrm_event *e;
	struct task_struct *task = (struct task_struct *)ctx->args[0];

	e = bpf_ringbuf_reserve(&events, sizeof(*e), 0);
	if (!e) {
		count_lost();
		return 0;
	}

	fill_common(e, (__u32)BPF_CORE_READ(task, pid),
		    (__u32)BPF_CORE_READ(task, tgid),
		    (__u32)BPF_CORE_READ(task, real_parent, pid), LRM_EV_EXIT);
	e->exit_code = BPF_CORE_READ(task, exit_code);
	BPF_CORE_READ_STR_INTO(&e->comm, task, comm);

	bpf_ringbuf_submit(e, 0);
	return 0;
}

char LICENSE[] SEC("license") = "GPL";
