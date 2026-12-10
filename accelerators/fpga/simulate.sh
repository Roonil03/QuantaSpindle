#!/bin/sh
# Build the one-job binary transport against the actual SystemVerilog top.
set -eu
cd "$(dirname "$0")"
variant=${1:-baseline}
case "$variant" in
  baseline) optimized=0; code=1 ;;
  pipeline) optimized=1; code=2 ;;
  *) echo 'usage: sh simulate.sh [baseline|pipeline]' >&2; exit 2 ;;
esac
build="$PWD/build/$variant"
mkdir -p "$build"
verilator --cc --exe --build -j 4 --top-module histogram \
  --Mdir "$build" -GOPTIMIZED="$optimized" -CFLAGS "-O2 -DQS_VARIANT=$code" \
  "$PWD/rtl/histogram.sv" "$PWD/sim/runner.cpp" -o qs-histogram
