# Streaming portfolio tail risk on FPGA

The Go host runs the existing scenario engine, computes signed losses with `PortfolioLoss` and sends a bounded job to a histogram core. The core returns counts. Go computes VaR and expected shortfall (ES) estimates and bounds and checks them against sorted losses. This is an opt-in reduction after scenario generation. The normal CPU and CUDA paths have no FPGA dependencies.

## Quickstart

Use a checkout containing `cmd/qsfpga` and Go 1.27.1. Run these commands at the repository root. The Go comparison works on its own.

```sh
mkdir -p accelerators/fpga/build
go build -o accelerators/fpga/build/qsfpga ./cmd/qsfpga
accelerators/fpga/build/qsfpga -mode go -source portfolio -paths 4096 -seed 17
```

The simulator targets Linux, including Ubuntu in WSL. Build and run both executables in the same environment. The tested Ubuntu 24.04 packages for simulation are `verilator`, `g++`, `make` and `python3`. The routing commands also use `yosys` and `nextpnr-ecp5` with its chip database. For the optional toolchain on Ubuntu, run the following in a development environment with package installation access.

```sh
sudo apt-get update
sudo apt-get install --no-install-recommends verilator g++ make python3 yosys nextpnr-ecp5
sh accelerators/fpga/simulate.sh pipeline
accelerators/fpga/build/qsfpga -mode rtl-sim \
  -runner accelerators/fpga/build/pipeline/qs-histogram \
  -source portfolio -paths 4096 -seed 17
```

Look for `execution_path` equal to `rtl-sim`, `simulator_variant` equal to `pipeline` and `accepted` equal to `samples`. Each job returns 256 bin counts and two risk entries. Compare the input hashes, counts and risk with the Go invocation. A mismatched bin, invalid frame or failed audit terminates the affected job with an error. Timing and execution labels vary by runner. The [host guide](fpga-host.md) covers stdin, job splitting, the versioned binary protocol and timeout handling.

## Choose a workload

- Use `-source portfolio` for a two-asset correlated simulation or `-source stdin` for signed cash losses, one per line. A positive number means a loss.
- Each job accepts 1 to 1,048,576 observations in [−128, 128]. Choose one consistent cash unit for the entire stream. The host rejects out-of-range inputs before rounding. Statistics from split jobs describe each job separately.
- Use `-stall 3` with an RTL runner to delay new input offers and output acceptance every third cycle. The sender holds any outstanding offer. [Frame timing](fpga-stream.md)
- Use `midpoint_estimate` for an approximation. Use `original_bounds` to enclose the unrounded empirical value or `quantized_bounds` for the decoded fixed-point sample. The offline comparison separates rounding, binning and implementation differences. [Numeric contract](fpga-numeric.md)
- The core uses bounded storage. The CLI buffers one job for transfer, comparison and sorting. The sorted audit runs after timed processing. It adds time and memory to the complete process.

## Rebuild the comparison

```sh
for variant in baseline pipeline; do
  sh accelerators/fpga/simulate.sh "$variant"
  sh accelerators/fpga/route.sh "$variant"
done
python3 scripts/benchmark-fpga.py --repeats 3
```

The scripts generate a fresh Verilated executable per design and run Yosys and nextpnr on the Lattice ECP5-25K, CABGA381, speed grade 6, at a 50 MHz constraint. Placement seeds are 1, 2 and 3. Allowing unconstrained pin placement makes this a core routing experiment. The results describe internal register timing and exclude external board wiring and IO constraints. Inspect each route log and JSON report in `accelerators/fpga/reports/<variant>/`. The benchmark writes `trials.jsonl` and `summary.json` locally under `accelerators/fpga/reports/`. The build and report directories are ignored.

No supported physical board was available. Physical transfer time, board throughput, power, vendor emulation and end-to-end hardware speedup remain unmeasured. Explicit `-mode hardware` fails. The original [board configuration template](../examples/fpga-v1.json) retains unavailable values for board identity, image, driver and clock. It is reserved for later transport validation. The simulator consumes the documented binary protocol and loads no board image.

- [Measured timings, accuracy and routed resources](fpga-results.md)
- [Independent case generation and public checks](../text-context.md#streaming-portfolio-losses)
- [Contributor instructions](../CONTRIBUTING.md)
