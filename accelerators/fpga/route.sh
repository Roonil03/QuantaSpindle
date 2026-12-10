#!/bin/sh
# Logic-only ECP5 experiment. No physical pin or external IO timing assumptions.
set -eu
cd "$(dirname "$0")"
dir=reports/baseline
mkdir -p "$dir"
yosys -ql "$dir/synthesis.log" -p "read_verilog -sv rtl/histogram.sv; synth_ecp5 -top histogram -json $dir/design.json; stat"
for seed in 1 2 3; do
    nextpnr-ecp5 --25k --package CABGA381 --speed 6 --freq 50 \
      --seed "$seed" --lpf-allow-unconstrained --json "$dir/design.json" \
      --report "$dir/route-$seed.json" --textcfg "$dir/route-$seed.config" \
      > "$dir/route-$seed.log" 2>&1 || {
        tail -40 "$dir/route-$seed.log" >&2
        exit 1
      }
done
