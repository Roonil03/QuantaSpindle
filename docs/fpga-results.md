# FPGA histogram measurements

The pipelined core accepted one sample per clock on both uniform and single-bin streams. At 65,536 samples its simulated job length fell from 131,841 to 66,306 clocks. It uses 38 additional LUT4s and 23 additional registers. Both designs use one embedded RAM block. All 111 benchmark invocations agreed on every matched bin count and risk result.

The fastest measured end-to-end path for the large ordinary workload was Go. At 1,048,576 observations the median job took 117.66 ms in Go, 402.14 ms with the baseline simulator and 270.71 ms with the pipelined simulator. These times include generation and exclude the separate sorted audit. The full CLI times below include the audit. **Physical FPGA execution, transport and hardware speedup are unmeasured.**

## Reproduction

Measured source [`f064e243910ec1ac5b305c87695307171ce10f34`](https://github.com/Roonil03/QuantaSpindle/commit/f064e243910ec1ac5b305c87695307171ce10f34) includes both variants and the benchmark script. The build uses Go 1.27.1, `GOOS=linux`, `GOARCH=amd64`, `CGO_ENABLED=0`, and `GOMAXPROCS=4` during trials. The host was an Intel Core i9-11900H with 16 logical CPUs running Ubuntu 24.04.1 under WSL2, kernel 6.18.58.1. The Linux Go executable was cross-built on Windows. Both simulator runners were built in Linux using Verilator 5.020, GNU Make 4.3 and G++ 13.3.0. Other tools were CPython 3.12.3, Icarus Verilog 12.0, Yosys 0.33 (2584903a060) and nextpnr-ecp5 with chip database 0.6-3build5.

Run these commands from a clean checkout of the measured commit in Linux. [Quickstart and Ubuntu prerequisites](fpga.md)

```sh
mkdir -p accelerators/fpga/build
CGO_ENABLED=0 go build -buildvcs=true -o accelerators/fpga/build/qsfpga ./cmd/qsfpga
for variant in baseline pipeline; do
  sh accelerators/fpga/simulate.sh "$variant"
  sh accelerators/fpga/route.sh "$variant"
done
python3 scripts/benchmark-fpga.py --repeats 3
```

The harness uses seed 602 and the `synthetic-pcg-v1` generator. It rotates the runner order across three fresh-process repetitions of each of 37 cases. The first nine workloads cross three distributions and three sizes with all three runners. Two additional workloads each use Go and both RTL variants with and without stalls. Each combination replays identical losses. The repetitions measure timing variability and add no new statistical observations. Input hashes, counts and risk must match before a workload passes. [Generators and timing definitions](fpga-host.md) · [Benchmark driver](../scripts/benchmark-fpga.py)

## Bottleneck and backpressure

The serialized core reads a counter and commits it on a separate cycle. A cycle trace shows an idle input handshake opportunity after every accepted word, including when addresses differ. The optimized design overlaps the next read with the pending write. If both addresses match, it forwards the updated value and suppresses the colliding memory read. This removes the extra input cycle even for a single hot bin. A final pending update drains before results are read.

With no stalls, the baseline takes `2N + 769` clocks per job and the pipeline takes `N + 770`. Both include the start transfer, 256 clearing clocks and sequential output. For sizes 4,096, 65,536 and 1,048,576, the baseline takes 8,961, 131,841 and 2,097,921 clocks. The pipeline takes 4,866, 66,306 and 1,049,346. Fixed overhead matters most on shorter jobs.

A stall period of 3 suppresses new offers and output readiness every third job cycle. A previously offered input stays valid through a stall. The baseline can absorb these input bubbles during its write cycles. The pipeline's input phase grows to about 1.5 clocks per sample. The 50 MHz column is a clock-based core projection including clear and drain. The last column measures elapsed job time on the simulator host.

| Input | Core | Stall period | Input clocks | Output clocks | Total clocks | Input clocks/sample | Total clocks/sample | 50 MHz Msample/s | Simulated job ms |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|
| spread | baseline | 0 | 131,071 | 511 | 131,841 | 1.99998 | 2.01173 | 24.85 | 33.501 |
| spread | pipeline | 0 | 65,536 | 511 | 66,306 | 1.00000 | 1.01175 | 49.42 | 23.627 |
| spread | baseline | 3 | 131,071 | 767 | 132,097 | 1.99998 | 2.01564 | 24.81 | 31.680 |
| spread | pipeline | 3 | 98,303 | 766 | 99,328 | 1.49998 | 1.51563 | 32.99 | 26.422 |
| hot | baseline | 0 | 131,071 | 511 | 131,841 | 1.99998 | 2.01173 | 24.85 | 29.759 |
| hot | pipeline | 0 | 65,536 | 511 | 66,306 | 1.00000 | 1.01175 | 49.42 | 22.707 |
| hot | baseline | 3 | 131,071 | 767 | 132,097 | 1.99998 | 2.01564 | 24.81 | 31.278 |
| hot | pipeline | 3 | 98,303 | 766 | 99,328 | 1.49998 | 1.51563 | 32.99 | 28.368 |

## Routed estimates

Yosys mapped both variants to a Lattice ECP5-25K, CABGA381 package, speed grade 6. Each nextpnr placement used a 50 MHz clock constraint. All six met the constraint. LUT4, flip-flop and DP16KD counts come from the synthesized netlist. The packed combinational-cell count includes carry logic. The period margin is the estimated internal clock slack computed as `20 ns − 1000 / Fmax_MHz`. The last column divides routed Fmax by the initiation interval for continuously available input. Unconstrained pin locations, external IO timing, host transfers and framing overhead limit the interpretation of these estimates.

| Core | Seed | LUT4 | Registers | DP16KD | Packed COMB | Fmax MHz | Margin ns | Peak input Msample/s |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| baseline | 1 | 205 | 65 | 1 | 373 | 93.84 | 9.343 | 46.92 |
| baseline | 2 | 205 | 65 | 1 | 373 | 95.00 | 9.474 | 47.50 |
| baseline | 3 | 205 | 65 | 1 | 373 | 93.82 | 9.341 | 46.91 |
| pipeline | 1 | 243 | 88 | 1 | 411 | 75.23 | 6.708 | 75.23 |
| pipeline | 2 | 243 | 88 | 1 | 411 | 74.33 | 6.547 | 74.33 |
| pipeline | 3 | 243 | 88 | 1 | 411 | 79.94 | 7.490 | 79.94 |

The median routed Fmax fell from 93.84 to 75.23 MHz. The corresponding peak input estimate rose from 46.92 to 75.23 million samples/s because the pipeline accepts twice as many samples per clock.

## Empirical accuracy

Each row applies unchanged to Go, baseline RTL and pipelined RTL. The exact columns come from sorting the original observations. Estimates are histogram midpoints. Q denotes the signed change from sorting independently quantized observations instead. B denotes the independent histogram midpoint minus the quantized sorted value. The remaining implementation error is the reported estimate minus that independent midpoint. All values are in cash units. ES uses the stated count of largest losses.

All original and rounded statistics were inside their respective bounds. Across both confidence levels and all workloads, the maximum absolute quantization error was 0.0000076294, the maximum absolute binning error was 0.5 and the largest absolute implementation difference was 1.43 × 10⁻¹⁴ or less, from floating-point midpoint rounding. There were zero input-word or bin-count discrepancies. A loss close to an integer edge can round across that edge. The boundary workload shows why the bounds matter even when Q is small. [Independent reference and interval construction](fpga-numeric.md)

| Input | N | Level | Tail N | Exact VaR | Est. VaR | VaR Q | VaR B | Exact ES | Est. ES | ES Q | ES B |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| ordinary | 4,096 | 95% | 205 | 9.81659 | 9.50000 | 3.14e-6 | -0.316589 | 12.30984 | 12.30976 | 2.68e-7 | -0.000089 |
| ordinary | 4,096 | 99% | 41 | 13.97685 | 13.50000 | 1.92e-6 | -0.476852 | 15.29236 | 15.35366 | 7.13e-7 | 0.061297 |
| ordinary | 65,536 | 95% | 3,277 | 9.81114 | 9.50000 | 3.94e-7 | -0.311142 | 12.24971 | 12.26289 | 9.36e-8 | 0.013186 |
| ordinary | 65,536 | 99% | 656 | 13.78937 | 13.50000 | 1.47e-6 | -0.289368 | 15.57704 | 15.58232 | 1.69e-7 | 0.005276 |
| ordinary | 1,048,576 | 95% | 52,429 | 9.88030 | 9.50000 | -2.68e-6 | -0.380295 | 12.30800 | 12.32073 | -4.25e-9 | 0.012728 |
| ordinary | 1,048,576 | 99% | 10,486 | 13.86241 | 13.50000 | -3.90e-8 | -0.362411 | 15.72265 | 15.73450 | 1.51e-8 | 0.011855 |
| heavy | 4,096 | 95% | 205 | 14.06544 | 14.50000 | 2.21e-6 | 0.434555 | 26.34152 | 26.36341 | -7.08e-8 | 0.021890 |
| heavy | 4,096 | 99% | 41 | 30.57859 | 30.50000 | -6.20e-6 | -0.078583 | 52.60601 | 52.57317 | -9.55e-7 | -0.032837 |
| heavy | 65,536 | 95% | 3,277 | 13.38812 | 13.50000 | 3.53e-6 | 0.111877 | 25.30466 | 25.32179 | -1.27e-7 | 0.017126 |
| heavy | 65,536 | 99% | 656 | 30.59548 | 30.50000 | -3.94e-6 | -0.095474 | 48.97867 | 48.97713 | -1.59e-7 | -0.001531 |
| heavy | 1,048,576 | 95% | 52,429 | 13.66951 | 13.50000 | -1.71e-6 | -0.169510 | 25.96887 | 25.97533 | 2.90e-8 | 0.006454 |
| heavy | 1,048,576 | 99% | 10,486 | 31.45669 | 31.50000 | -6.74e-6 | 0.043320 | 50.55071 | 50.54816 | 6.76e-8 | -0.002554 |
| boundary | 4,096 | 95% | 205 | 116.00001 | 116.50000 | 3.81e-6 | 0.499985 | 122.74634 | 123.01220 | 1.12e-7 | 0.265853 |
| boundary | 4,096 | 99% | 41 | 126.00001 | 126.50000 | -7.63e-6 | 0.500000 | 127.24390 | 127.25610 | 3.72e-7 | 0.012193 |
| boundary | 65,536 | 95% | 3,277 | 115.00001 | 115.50000 | 3.81e-6 | 0.499985 | 122.15044 | 122.43287 | -2.44e-8 | 0.282423 |
| boundary | 65,536 | 99% | 656 | 126.00000 | 126.50000 | 0.00e+0 | 0.500000 | 127.25610 | 127.27439 | -6.63e-7 | 0.018292 |
| boundary | 1,048,576 | 95% | 52,429 | 115.99999 | 115.50000 | -3.81e-6 | -0.499985 | 122.05074 | 122.34709 | 3.20e-8 | 0.296353 |
| boundary | 1,048,576 | 99% | 10,486 | 126.00000 | 126.50000 | 3.81e-6 | 0.500000 | 127.16708 | 127.22563 | -5.01e-7 | 0.058553 |
| spread | 65,536 | 95% | 3,277 | 115.09621 | 115.50000 | -5.62e-6 | 0.403793 | 121.60664 | 121.59765 | -5.20e-8 | -0.008992 |
| spread | 65,536 | 99% | 656 | 125.45413 | 125.50000 | 7.03e-6 | 0.045868 | 126.71398 | 126.65701 | -9.51e-8 | -0.056972 |
| hot | 65,536 | 95% | 3,277 | 19.72480 | 19.50000 | -4.81e-6 | -0.224792 | 19.73751 | 19.50000 | -7.80e-8 | -0.237513 |
| hot | 65,536 | 99% | 656 | 19.74503 | 19.50000 | -1.95e-6 | -0.245026 | 19.74749 | 19.50000 | -4.21e-8 | -0.247488 |

## Measured wall time

All time columns are milliseconds. Each column is the median of three runs and may not sum to the median total. Prep includes quantization, hashing and any request encoding. Transfer covers simulator reads and writes. Compute is Go counting or Verilator model execution. Launch includes remaining subprocess overhead. Finish covers reply validation and both risk summaries. Job spans generation through finish. CLI includes the sorted audit, process startup and JSON output. The last column uses the job total, in millions of samples per second. A runner suffix of `/ 3` indicates backpressure.

| Input | N | Runner | Generate | Prep | Transfer | Compute | Launch | Finish | Job | Audit | CLI | Msample/s |
|---|---:|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| ordinary | 4,096 | go | 0.291 | 0.156 | 0.000 | 0.013 | 0.000 | 1.264 | 1.722 | 4.077 | 11.560 | 2.378 |
| ordinary | 4,096 | baseline | 0.548 | 0.293 | 0.086 | 2.166 | 8.245 | 1.048 | 12.559 | 4.082 | 22.634 | 0.326 |
| ordinary | 4,096 | pipeline | 0.283 | 0.286 | 0.072 | 1.813 | 7.765 | 1.042 | 11.332 | 4.564 | 21.774 | 0.361 |
| ordinary | 65,536 | go | 4.882 | 2.587 | 0.000 | 0.213 | 0.000 | 2.340 | 9.554 | 59.921 | 110.843 | 6.859 |
| ordinary | 65,536 | baseline | 6.198 | 3.299 | 0.782 | 17.033 | 7.927 | 1.040 | 37.751 | 56.700 | 106.191 | 1.736 |
| ordinary | 65,536 | pipeline | 4.590 | 3.925 | 0.647 | 9.256 | 9.682 | 2.218 | 30.052 | 56.416 | 134.320 | 2.181 |
| ordinary | 1,048,576 | go | 70.630 | 40.770 | 0.000 | 4.968 | 0.000 | 2.371 | 117.656 | 974.014 | 1144.882 | 8.912 |
| ordinary | 1,048,576 | baseline | 69.566 | 43.789 | 9.659 | 273.112 | 9.129 | 2.523 | 402.136 | 1040.018 | 1520.389 | 2.608 |
| ordinary | 1,048,576 | pipeline | 69.661 | 43.201 | 9.070 | 135.689 | 8.792 | 2.452 | 270.707 | 994.697 | 1311.812 | 3.873 |
| heavy | 4,096 | go | 0.301 | 0.151 | 0.000 | 0.014 | 0.000 | 1.255 | 1.792 | 4.849 | 13.344 | 2.286 |
| heavy | 4,096 | baseline | 0.436 | 0.214 | 0.071 | 2.200 | 7.901 | 1.037 | 11.864 | 4.077 | 22.877 | 0.345 |
| heavy | 4,096 | pipeline | 0.310 | 0.168 | 0.068 | 1.514 | 6.813 | 1.021 | 9.867 | 3.710 | 19.527 | 0.415 |
| heavy | 65,536 | go | 4.554 | 2.485 | 0.000 | 0.222 | 0.000 | 2.290 | 9.369 | 59.573 | 110.849 | 6.995 |
| heavy | 65,536 | baseline | 4.497 | 2.411 | 0.602 | 15.105 | 7.889 | 2.124 | 32.778 | 55.427 | 128.853 | 1.999 |
| heavy | 65,536 | pipeline | 4.680 | 2.463 | 0.649 | 9.396 | 7.552 | 2.321 | 26.976 | 57.612 | 126.939 | 2.429 |
| heavy | 1,048,576 | go | 81.240 | 36.263 | 0.000 | 3.564 | 0.000 | 2.580 | 123.774 | 976.791 | 1152.096 | 8.472 |
| heavy | 1,048,576 | baseline | 81.845 | 42.103 | 10.894 | 249.139 | 8.189 | 3.261 | 395.370 | 1021.101 | 1453.498 | 2.652 |
| heavy | 1,048,576 | pipeline | 79.373 | 44.749 | 7.212 | 139.698 | 9.216 | 2.284 | 289.833 | 998.042 | 1333.732 | 3.618 |
| boundary | 4,096 | go | 0.085 | 0.172 | 0.000 | 0.016 | 0.000 | 1.473 | 1.765 | 4.211 | 11.211 | 2.320 |
| boundary | 4,096 | baseline | 0.092 | 0.178 | 0.073 | 2.200 | 6.874 | 1.073 | 10.508 | 4.934 | 21.011 | 0.390 |
| boundary | 4,096 | pipeline | 0.127 | 0.197 | 0.065 | 1.518 | 6.982 | 1.079 | 9.928 | 4.160 | 19.666 | 0.413 |
| boundary | 65,536 | go | 1.268 | 2.337 | 0.000 | 0.213 | 0.000 | 2.194 | 6.092 | 52.915 | 105.331 | 10.758 |
| boundary | 65,536 | baseline | 1.172 | 2.416 | 0.592 | 15.625 | 7.369 | 2.050 | 30.513 | 52.512 | 121.777 | 2.148 |
| boundary | 65,536 | pipeline | 1.203 | 2.570 | 0.795 | 9.105 | 7.472 | 2.204 | 23.932 | 53.400 | 120.554 | 2.738 |
| boundary | 1,048,576 | go | 28.488 | 38.702 | 0.000 | 4.425 | 0.000 | 2.459 | 76.075 | 782.765 | 915.629 | 13.784 |
| boundary | 1,048,576 | baseline | 22.044 | 41.200 | 5.516 | 236.075 | 8.397 | 2.056 | 317.598 | 788.798 | 1152.542 | 3.302 |
| boundary | 1,048,576 | pipeline | 21.305 | 43.015 | 6.269 | 138.030 | 8.498 | 2.381 | 223.998 | 794.070 | 1089.676 | 4.681 |
| spread | 65,536 | go | 0.735 | 2.288 | 0.000 | 0.221 | 0.000 | 2.000 | 5.090 | 71.389 | 123.744 | 12.875 |
| spread | 65,536 | baseline | 0.689 | 2.802 | 0.729 | 16.608 | 9.597 | 2.427 | 33.501 | 66.594 | 149.291 | 1.956 |
| spread | 65,536 | pipeline | 0.757 | 2.480 | 0.671 | 9.389 | 8.802 | 2.099 | 23.627 | 63.216 | 129.737 | 2.774 |
| spread | 65,536 | baseline / 3 | 0.663 | 2.479 | 0.902 | 16.783 | 8.890 | 2.199 | 31.680 | 62.945 | 135.579 | 2.069 |
| spread | 65,536 | pipeline / 3 | 0.712 | 2.437 | 0.602 | 12.991 | 7.545 | 2.117 | 26.422 | 63.016 | 133.761 | 2.480 |
| hot | 65,536 | go | 0.677 | 2.172 | 0.000 | 0.212 | 0.000 | 1.879 | 4.936 | 51.824 | 100.346 | 13.277 |
| hot | 65,536 | baseline | 0.864 | 2.804 | 0.723 | 16.140 | 7.706 | 1.965 | 29.759 | 50.308 | 124.101 | 2.202 |
| hot | 65,536 | pipeline | 0.817 | 2.380 | 0.749 | 9.346 | 7.224 | 1.990 | 22.707 | 49.430 | 113.921 | 2.886 |
| hot | 65,536 | baseline / 3 | 0.749 | 2.446 | 0.623 | 18.624 | 7.704 | 1.941 | 31.278 | 50.110 | 125.731 | 2.095 |
| hot | 65,536 | pipeline / 3 | 0.725 | 2.723 | 0.735 | 13.698 | 8.267 | 2.156 | 28.368 | 51.626 | 124.091 | 2.310 |

## Verification scope

Directed simulation covered signed extrema, both inclusive endpoints, interior edges and neighboring codes, early and missing last markers, illegal counts, reset and cancellation during a job, stalled output, consecutive jobs and a full 1,048,576 hits to one bin. Six seeded differential frames of 8,192 losses per variant checked counts under stalls. Simulator assertions checked transfer and result behavior. The Go host checks framing, cancellation, bounded replies, timeouts, counts and risk against the independent sorted sample.

Yosys SAT temporal induction closed at depth two for both variants using a symbolic watched RAM address. After an initial synchronous reset, the checks allowed arbitrary stalls, subsequent resets and cancellations. They established conservation of valid samples including the pending write, correct counts at the selected address, full input before output and stable stalled responses until transfer or abort. The proof preserves writes and reads at the arbitrary address and allows unconstrained values elsewhere. A separate concrete full-memory induction attempt timed out at a 20-second solve limit. Icarus exercised the concrete 256-counter RTL. These results cover safety properties. They give no completion guarantee for a peer that stalls indefinitely.
