// Reference user-space loader for proc_events.bpf.o built directly on libbpf.
//
// This tool is provided to demonstrate the canonical libbpf workflow required
// by the specification. The Go backend uses the same object file through the
// pure-Go cilium/ebpf loader (see backend/internal/ebpf). Both attach the same
// raw tracepoints and consume the same ring buffer.
//
// Build: see ebpf/Makefile (target: loader). Requires libbpf, libelf, zlib.
// Run:   sudo ./lrm-ebpf-loader ./proc_events.bpf.o
//
// Every event is printed as a single JSON line to stdout.

#include <errno.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include <unistd.h>

#include <bpf/libbpf.h>
#include <bpf/bpf.h>

#include "../include/event.h"

static volatile sig_atomic_t stop;

static void on_sig(int sig)
{
	(void)sig;
	stop = 1;
}

static const char *type_name(__u32 t)
{
	switch (t) {
	case LRM_EV_EXEC: return "exec";
	case LRM_EV_FORK: return "fork";
	case LRM_EV_EXIT: return "exit";
	default: return "unknown";
	}
}

static void json_escape(char *dst, size_t n, const char *src, size_t srclen)
{
	size_t j = 0;
	for (size_t i = 0; i < srclen && src[i] && j + 2 < n; i++) {
		char c = src[i];
		if (c == '"' || c == '\\') {
			dst[j++] = '\\';
			dst[j++] = c;
		} else if ((unsigned char)c < 0x20) {
			dst[j++] = '?';
		} else {
			dst[j++] = c;
		}
	}
	dst[j] = '\0';
}

static int on_event(void *ctx, void *data, size_t len)
{
	(void)ctx;
	const struct lrm_event *e = data;
	char comm[sizeof(e->comm) * 2 + 1];
	json_escape(comm, sizeof(comm), e->comm, sizeof(e->comm));
	printf("{\"ts_ns\":%llu,\"type\":\"%s\",\"pid\":%u,\"ppid\":%u,\"tgid\":%u,\"exitCode\":%d,\"comm\":\"%s\"}\n",
	       (unsigned long long)e->ts_ns, type_name(e->type), e->pid, e->ppid,
	       e->tgid, e->exit_code, comm);
	return 0;
}

int main(int argc, char **argv)
{
	const char *obj_path = argc > 1 ? argv[1] : "./proc_events.bpf.o";
	struct bpf_object *obj;
	struct bpf_program *prog;
	struct ring_buffer *rb;
	struct bpf_map *map;
	int err;

	signal(SIGINT, on_sig);
	signal(SIGTERM, on_sig);

	obj = bpf_object__open_file(obj_path, NULL);
	err = libbpf_get_error(obj);
	if (err) {
		fprintf(stderr, "open %s: %s\n", obj_path, strerror(-err));
		return 1;
	}
	if (bpf_object__load(obj)) {
		fprintf(stderr, "load %s failed: %s (need root/CAP_BPF and BTF)\n",
			obj_path, strerror(errno));
		bpf_object__close(obj);
		return 1;
	}

	const char *tps[][2] = {
		{"handle_exec", "sched_process_exec"},
		{"handle_fork", "sched_process_fork"},
		{"handle_exit", "sched_process_exit"},
	};
	struct bpf_link *links[3] = {0};
	for (int i = 0; i < 3; i++) {
		prog = bpf_object__find_program_by_name(obj, tps[i][0]);
		if (!prog) {
			fprintf(stderr, "program %s not found\n", tps[i][0]);
			bpf_object__close(obj);
			return 1;
		}
		links[i] = bpf_program__attach_raw_tracepoint(prog, tps[i][1]);
		err = libbpf_get_error(links[i]);
		if (err) {
			fprintf(stderr, "attach %s: %s\n", tps[i][1], strerror(-err));
			bpf_object__close(obj);
			return 1;
		}
	}

	map = bpf_object__find_map_by_name(obj, "events");
	if (!map) {
		fprintf(stderr, "map events not found\n");
		bpf_object__close(obj);
		return 1;
	}
	rb = ring_buffer__new(bpf_map__fd(map), on_event, NULL, NULL);
	if (!rb) {
		fprintf(stderr, "ring_buffer__new failed\n");
		bpf_object__close(obj);
		return 1;
	}

	fprintf(stderr, "attached; streaming events (Ctrl-C to stop)\n");
	while (!stop) {
		err = ring_buffer__poll(rb, 200);
		if (err == -EINTR) {
			err = 0;
		}
		if (err < 0) {
			fprintf(stderr, "poll: %s\n", strerror(-err));
			break;
		}
	}

	ring_buffer__free(rb);
	for (int i = 0; i < 3; i++)
		if (links[i])
			bpf_link__destroy(links[i]);
	bpf_object__close(obj);
	return 0;
}
