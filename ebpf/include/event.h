#ifndef LRM_EVENT_H
#define LRM_EVENT_H

/* Shared event layout between the eBPF program and user space. Keep in sync
 * with backend/internal/ebpf/collector.go (Event struct). */
enum lrm_event_type {
	LRM_EV_EXEC = 0,
	LRM_EV_FORK = 1,
	LRM_EV_EXIT = 2,
};

struct lrm_event {
	__u32 pid;
	__u32 ppid;
	__u32 tgid;
	__u32 type;
	__s32 exit_code;
	__u32 reserved;
	__u64 ts_ns;
	char comm[16];
};

#endif
