#!/bin/sh
# Build the one-job binary transport against the actual SystemVerilog top.
set -eu
cd "$(dirname "$0")"
build="$PWD/build/baseline"
mkdir -p "$build"
verilator --cc --exe --build -j 4 --top-module histogram \
  --Mdir "$build" -CFLAGS "-O2 -DQS_VARIANT=1" \
  "$PWD/rtl/histogram.sv" "$PWD/sim/runner.cpp" -o qs-histogram
