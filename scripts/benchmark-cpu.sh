#!/bin/sh
set -eu
# Run inside the pinned Go container from docs/benchmarks.md.
mkdir -p benchmarks/generated local/linux
{
  go version
  go env GOOS GOARCH CGO_ENABLED
  uname -a
  cat /proc/cpuinfo
  cat /proc/meminfo
} > benchmarks/generated/environment.txt
go build -o local/linux/qsbench ./cmd/qsbench
local/linux/qsbench -backend cpu -paths 4096,16384,65536 \
  -batches 128 -cpu-batches 128,1024 -workers 1,4,8 -trials 5 > benchmarks/generated/cpu.jsonl
