# Linux Resource Monitor & Analyzer - research prototype
#
# Common targets:
#   make deps      - fetch local libbpf headers (no root needed)
#   make ebpf      - compile the CO-RE eBPF object
#   make backend   - build the Go server into bin/lrm-server
#   make frontend  - install deps and build the React app into frontend/dist
#   make build     - ebpf + backend + frontend
#   make run       - build and run the backend (serves the built frontend)
#   make test      - run Go unit/integration tests
#   make loader    - build the reference libbpf C loader
#   make vmlinux   - regenerate ebpf/include/vmlinux.h with bpftool
#   make clean

SHELL := /bin/bash
ROOT := $(shell pwd)
GO := go
CLANG := clang

BPF_OBJ := ebpf/proc_events.bpf.o
BPF_SRC := ebpf/src/proc_events.bpf.c
SYSROOT := third_party/sysroot
BPF_CFLAGS := -O2 -g -target bpf -D__TARGET_ARCH_x86 -Iebpf/include -I$(SYSROOT)/usr/include -I/usr/include

.PHONY: all deps ebpf backend frontend build run dev test loader vmlinux clean verify

all: build

deps:
	@if [ ! -f $(SYSROOT)/usr/include/bpf/bpf_helpers.h ]; then \
		./scripts/bootstrap-libbpf.sh; \
	else \
		echo "libbpf headers present"; \
	fi

ebpf: deps $(BPF_OBJ)

$(BPF_OBJ): $(BPF_SRC) ebpf/include/event.h ebpf/include/vmlinux.h
	$(CLANG) $(BPF_CFLAGS) -c $(BPF_SRC) -o $(BPF_OBJ)
	@echo "built $(BPF_OBJ)"

vmlinux:
	bpftool btf dump file /sys/kernel/btf/vmlinux format c > ebpf/include/vmlinux.h
	@echo "regenerated ebpf/include/vmlinux.h"

backend:
	cd backend && $(GO) build -o $(ROOT)/bin/lrm-server ./cmd/server
	@echo "built bin/lrm-server"

frontend:
	cd frontend && npm install --no-audit --no-fund && npm run build
	@echo "built frontend/dist"

build: ebpf backend frontend

run: build
	./bin/lrm-server

dev:
	@echo "Run these in two terminals:"
	@echo "  1) cd backend && go run ./cmd/server        # API on :8080"
	@echo "  2) cd frontend && npm run dev               # UI on :5173 (proxied)"

test:
	cd backend && $(GO) test ./...

loader: deps
	@if [ ! -f $(SYSROOT)/usr/lib/x86_64-linux-gnu/libbpf.a ]; then \
		echo "static libbpf not found in $(SYSROOT); install libbpf-dev or rerun make deps"; exit 1; \
	fi
	mkdir -p bin
	gcc -O2 -Wall -I$(SYSROOT)/usr/include -Iebpf/include \
		-o bin/lrm-ebpf-loader ebpf/src/loader.c \
		$(SYSROOT)/usr/lib/x86_64-linux-gnu/libbpf.a \
		$(SYSROOT)/usr/lib/x86_64-linux-gnu/libelf.a -lz -l:libzstd.so.1
	@echo "built bin/lrm-ebpf-loader"

clean:
	rm -rf bin
	rm -f $(BPF_OBJ)
	rm -rf frontend/dist
