#!/usr/bin/env bash
# Fetch libbpf/elf development headers and static libraries into a local sysroot
# WITHOUT requiring root. This is only needed to compile the eBPF C program and
# the reference libbpf loader. If the packages are already installed system-wide
# the Makefile can use them instead.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SYS="$ROOT/third_party/sysroot"
TMP="$ROOT/third_party/.download"

if [ -f "$SYS/usr/include/bpf/bpf_helpers.h" ] && [ -f "$SYS/usr/include/libelf.h" ]; then
  echo "libbpf headers already present in $SYS"
  exit 0
fi

mkdir -p "$SYS" "$TMP"
cd "$TMP"

echo "Downloading libbpf-dev and libelf-dev packages..."
if ! apt-get download libbpf-dev libelf-dev 2>/dev/null; then
  echo "apt-get download failed. Install the packages with:" >&2
  echo "  sudo apt-get install -y libbpf-dev libelf-dev" >&2
  echo "or re-run this script with network access." >&2
  exit 1
fi

for deb in ./*.deb; do
  echo "Extracting $deb"
  dpkg-deb -x "$deb" "$SYS"
done

rm -rf "$TMP"
echo "Done. Headers are in $SYS/usr/include"
