#!/usr/bin/env python3
"""Run matched Go and Verilated histogram jobs and summarize routes and timings."""

import argparse
from collections import Counter
import hashlib
import json
import os
from pathlib import Path
import statistics
import subprocess
import time


ROOT = Path(__file__).resolve().parents[1]
FPGA = ROOT / "accelerators" / "fpga"
BUILD = FPGA / "build"
REPORTS = FPGA / "reports"
SEED = 602
VARIANTS = ("baseline", "pipeline")
SIZES = (4096, 65536, 1048576)
PHASES = ("generation", "preparation", "transfer", "processing", "finish",
          "process_overhead", "total", "audit")


def workloads():
    for source in ("ordinary", "heavy", "boundary"):
        for size in SIZES:
            yield source, size, (0,)
    for source in ("spread", "hot"):
        yield source, 65536, (0, 3)


def routes(variant):
    folder = REPORTS / variant
    design = json.loads((folder / "design.json").read_text())
    cells = Counter(c["type"] for c in design["modules"]["histogram"]["cells"].values())
    placements = []
    for seed in (1, 2, 3):
        data = json.loads((folder / f"route-{seed}.json").read_text())
        clock, = data["fmax"].values()
        frequency, target = clock["achieved"], clock["constraint"]
        placements.append(dict(seed=seed, fmax_mhz=frequency, target_mhz=target,
                               period_margin_ns=1000 / target - 1000 / frequency,
                               comb=data["utilization"]["TRELLIS_COMB"]["used"]))
    return dict(lut4=cells["LUT4"], registers=cells["TRELLIS_FF"],
                block_ram=cells["DP16KD"], placements=placements)


def run(source, size, variant, stall):
    args = [BUILD / "qsfpga", "-source", source, "-paths", str(size),
            "-seed", str(SEED), "-timeout", "120s"]
    if variant == "go":
        args.extend(["-mode", "go"])
    else:
        args.extend(["-mode", "rtl-sim", "-runner", BUILD / variant / "qs-histogram",
                     "-stall", str(stall)])
    start = time.perf_counter_ns()
    output = subprocess.check_output(args, timeout=150)
    wall = time.perf_counter_ns() - start
    result = json.loads(output)
    mode = "go-cpu" if variant == "go" else "rtl-sim"
    if (result["execution_path"] != mode or result.get("simulator_variant", "go") != variant
            or result["stall_period"] != stall or result["source"] != source
            or result["seed"] != SEED or result["samples"] != size
            or result["accepted"] != size or sum(result["counts"]) != size):
        raise ValueError(f"unexpected workload or execution path for {args}")
    if [r["confidence"] for r in result["risk"]] != [0.95, 0.99]:
        raise ValueError("missing risk level")
    result["process_wall_ns"] = wall
    return result


def summarize(records):
    phases = {key: statistics.median(r["timing_ns"].get(key, 0) for r in records)
              for key in PHASES}
    phases["cli_wall"] = statistics.median(r["process_wall_ns"] for r in records)
    first = records[0]
    cycles = first.get("simulated_cycles")
    if any(row.get("simulated_cycles") != cycles for row in records):
        raise ValueError("non-replayable RTL cycle count")
    return dict(variant=first.get("simulator_variant", "go"), stall=first["stall_period"],
                median_ns=phases, cycles=cycles,
                samples_per_second=first["samples"] * 1e9 / phases["total"])


def benchmark(source, size, stalls, repeats, log):
    cases = [("go", 0)] + [(name, stall) for stall in stalls for name in VARIANTS]
    trials = {case: [] for case in cases}
    reference = None
    for repeat in range(repeats):
        # Rotate order to distribute launch and thermal effects.
        offset = repeat % len(cases)
        for variant, stall in cases[offset:] + cases[:offset]:
            row = run(source, size, variant, stall)
            comparable = {key: row[key] for key in
                          ("loss_sha256", "word_sha256", "counts", "risk")}
            if reference is None:
                reference = comparable
            if comparable != reference:
                raise ValueError(f"matched comparison failed for {source}/{size}/{variant}")
            trials[variant, stall].append(row)
            print(json.dumps(dict(repeat=repeat + 1, result=row)), file=log, flush=True)
    return dict(source=source, samples=size, loss_sha256=reference["loss_sha256"],
                risk=reference["risk"], runners=[summarize(trials[case]) for case in cases])


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repeats", type=int, default=3)
    args = parser.parse_args()
    if args.repeats < 1:
        parser.error("--repeats must be positive")
    os.environ["GOMAXPROCS"] = "4"
    results = dict(seed=SEED, repeats=args.repeats, gomaxprocs=4,
                   routes={v: routes(v) for v in VARIANTS}, workloads=[])
    binaries = [BUILD / "qsfpga"] + [BUILD / v / "qs-histogram" for v in VARIANTS]
    results["executables"] = {str(p.relative_to(BUILD)): hashlib.sha256(p.read_bytes()).hexdigest()
                              for p in binaries}
    with (REPORTS / "trials.jsonl").open("w", encoding="utf-8") as log:
        for source, size, stalls in workloads():
            results["workloads"].append(benchmark(source, size, stalls, args.repeats, log))
            print(f"Matched {source} at {size:,} samples", flush=True)
    summary = REPORTS / "summary.json"
    summary.write_text(json.dumps(results, indent=2, allow_nan=False) + "\n", encoding="utf-8")
    print(summary)


if __name__ == "__main__":
    main()
