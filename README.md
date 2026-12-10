# QuantaSpindle

![License: GPL version 3](https://img.shields.io/badge/license-GPL--3.0-blue)
![Go version](https://img.shields.io/badge/Go-1.27.1-00ADD8)
[![Checks](https://github.com/Roonil03/QuantaSpindle/actions/workflows/checks.yml/badge.svg)](https://github.com/Roonil03/QuantaSpindle/actions/workflows/checks.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/Roonil03/QuantaSpindle.svg)](https://pkg.go.dev/github.com/Roonil03/QuantaSpindle@v0.1.5)

QuantaSpindle is a Go library and CLI for reproducible synthetic financial market scenarios. It provides bounded CPU simulation and an optional native CUDA backend, with ordered results, cancellation, and explicit model assumptions.

The CLI chooses CPU or CUDA before generating a run's output. It keeps the requested financial model, seed and output fields. The execution backend determines the random generator, so pin `-backend cpu` or `-backend cuda` when replaying a run.

## Install and run

Use the official Go 1.27.1 toolchain or a later supported release. Building the library and CLI, including the GUI, requires no external Go modules. CPU-only builds need no CUDA, C compiler, logger, or database.

Install the tagged library in your Go module:

```sh
go get github.com/Roonil03/QuantaSpindle@v0.1.5
```

Install and run the CLI:

```sh
go install github.com/Roonil03/QuantaSpindle/cmd/quantaspindle@v0.1.5
quantaspindle -paths 10000 -steps 252 -seed 42 -workers 4 -batch 128 -summary-only
```

To build and try automatic selection from a checkout, run:

```sh
go run ./examples/basic
go run ./cmd/quantaspindle -backend auto -paths 4096 -steps 252 -seed 42 -summary-only
go run ./cmd/quantaspindle -backend auto -paths 262144 -steps 252 -seed 42 -summary-only
go build ./cmd/quantaspindle
```

The first JSON record identifies the requested and selected backend. A CPU-only machine can use the same tagged CLI installation.

CLI output is newline-delimited JSON. The first record contains configuration and toolchain provenance. Scenario records follow in ID order, then a summary. `-summary-only` omits individual records. Simulation or cleanup failures after run metadata emit an error record when stdout remains writable and never emit a successful final summary. A failed run returns a nonzero exit status and may already have delivered a prefix. Output failures can leave incomplete records or occur while flushing a summary, so check the exit status as well as the final record. `-timeout 30s` bounds the run. Interrupting the process cancels work.

`-config path.json` loads a strict JSON object over explicit defaults. Unknown fields, extra JSON values, and invalid parameters return errors. Explicit flags override matching config values. `-store-paths` requests asset-major paths including the initial price. Use the Go API for custom models, sinks, portfolio holdings, and risk/impact summaries.

`-h` and `--help` print usage and exit successfully. Unknown flags and invalid inputs exit nonzero.

`-json-errors` additionally emits one JSON error record on writable stdout for flag, configuration, validation, or backend-selection failures before output begins. Stderr diagnostics and nonzero failure exits are retained. Once output is attempted, no startup error record is appended. After run metadata, simulation and cleanup failures emit their usual error record with `elapsed_ns` and available selection/CUDA statistics when stdout remains writable, regardless of this option. [CLI error records and option-scan rules](docs/cli-errors.md)

For long runs, opt into scenario-count progress on stderr while keeping stdout as newline-delimited JSON:

```sh
go run ./cmd/quantaspindle -paths 10000 -summary-only -progress-every 3000
```

This reports `quantaspindle: progress delivered=3000`, then 6000, 9000, and 10000. Counts reflect scenarios successfully accepted by the output sink, including scenarios omitted by `-summary-only`. Stdout is buffered. Reports can arrive in bursts after a concurrent wave finishes. The final count appears only if it differs from the last report, including on cancellation or failure, and does not imply successful completion. Check for a JSON `summary` record and a zero exit status to confirm success. `-progress-every 0` disables progress (the default). Negative intervals are rejected.

To inspect the resolved configuration without running a simulation:

```sh
go run ./cmd/quantaspindle -validate-only -config config.json -backend cpu -paths 5 -seed 42
```

This applies the same strict JSON parsing, explicit flag overrides, and configuration validation as a normal run, then emits exactly one record: `{"type":"validation","valid":true,"config":{...}}`. It checks flag names and values, rejects positional arguments, requires `-backend` to be `auto`, `cpu`, or `cuda`, and requires nonnegative `-timeout` and `-progress-every`. Configuration checks include dimensions, resource limits, asset parameters, transition probabilities, and correlation. Invalid input returns the same relevant error and nonzero status as a normal run. No backend is selected, CUDA runner is started, scenarios are generated, or run summary is emitted. The check does not establish device or runner availability or whether the chosen backend supports the model; `-cuda-runner` is accepted as a path without inspecting or executing it.

To preview automatic selection on this host, use `-select-only -backend auto`:

```sh
go run ./cmd/quantaspindle -select-only -backend auto -paths 262144 -steps 252
```

This emits exactly one `type:selection` record containing the requested config, selected backend, decision, effective `execution_config`, and the same build/host identity as run metadata. It closes opened resources before reporting success and generates no remaining scenarios or run summary. Unlike `-validate-only`, an eligible preview starts a trusted local CUDA runner and executes up to one full batch as a probe, then discards those results. A large batch can therefore incur significant work. A subsequent run makes a fresh selection. Preview does not reserve a device or guarantee future availability. Classified CUDA unavailability falls back to CPU and can produce a successful preview. Fatal probe errors, including protocol, execution, cancellation and deadline failures, exit nonzero without a successful selection record. A later shutdown failure also prevents that success record. `-json-errors` can encode these startup errors when stdout remains writable. `-select-only` requires `auto`, rejects ranges, and cannot be combined with `-validate-only`.

For a manual restart after retaining IDs 0 through 399999 from a CPU run, generate just the remaining IDs with the same configuration, seed, backend, and toolchain:

```sh
go run ./cmd/quantaspindle -backend cpu -paths 1000000 -start-id 400000 -count 600000 -seed 42
```

`-paths` remains the total scenario ID space; this command selects IDs `[400000, 1000000)` without renumbering IDs or changing their seeds. Both range flags are optional: omitting `-start-id` starts at zero, and omitting `-count` selects all remaining IDs. An explicit range requires `-backend cpu` or `-backend cuda`, including an explicitly requested full range. Auto ranges remain rejected; selecting a smaller count never silently changes routing. The start must be below `paths`, the count must be positive, and the count cannot exceed `paths - start-id`. Negative or overflowing values are rejected. This supports an external checkpoint workflow; callers must retain the delivered prefix and choose the restart ID themselves.

Explicit CUDA ranges support the same single-asset GBM model as full CUDA runs and validate that capability before starting a runner. Range session startup and each batch use the selected count for storage and batch-work limits, retaining the total `Paths` ID space. CUDA replay remains scoped to the same runner build, device, and toolchain. `-validate-only -backend cuda` remains a generic configuration check, including for ranges; it does not check CUDA capability or start a runner. [CUDA ranges and lifecycle](docs/cuda.md#scenario-ranges-and-selection-preview)

Explicit ranges add `"range":{"start_id":400000,"count":600000}` to metadata and the final summary record. The summary also includes `"scope":"range"`; its scenario count and means cover only the selected range. Without either range flag, the output schema and full-run behavior stay unchanged. Range storage validation uses the selected count and accounts for a partial final batch, while retaining the configured total ID space. `-validate-only` performs the same range checks and includes the requested range in its sole validation record. Progress and error `completed` counts measure scenarios delivered in this invocation, starting from zero, rather than absolute IDs.

To combine per-range aggregate means, weight each mean by its range's delivered scenario count, then divide by the total delivered count. Other aggregate statistics may require additional information. Simply averaging aggregate values is not a general merge procedure. The Go API exposes `Config.ValidateRange(startID, count)` and `RunRange(ctx, cfg, backend, startID, count, sink)` for the same absolute-ID selection and range-scoped summary. For mergeable range means without retaining scenarios, use `RunRangeWithState`. Its state records accepted IDs and rejects incompatible or overlapping merges. Use `MarshalBinary` and `UnmarshalBinary` to transport state between workers and the coordinator. Decoding validates the versioned dimensions and accepted ranges before replacing the destination. [Mergeable range summaries](docs/range-summary-state.md)

```go
package main

import (
    "context"
    "fmt"
    "log"

    qs "github.com/Roonil03/QuantaSpindle"
)

func main() {
    cfg := qs.DefaultConfig()
    cfg.Paths, cfg.Workers, cfg.BatchSize = 10000, 4, 128
    cfg.Seed = 42
    summary, err := qs.Run(context.Background(), cfg, qs.CPU{}, nil)
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println(summary.Scenarios, summary.MeanReturns)
}
```

## Local browser GUI

![A CPU simulation is running with Cancel available. Beside the settings, the histogram and risk measures show the last completed simulation.](docs/images/gui-running.webp)

The CPU is generating 500,000 scenarios. The metrics and histogram show the previous completed run of 10,000 scenarios, with 4,096 plotted.

Start the installed CLI's local console with this command.

```sh
quantaspindle gui
```

Open the **complete URL** printed in the terminal and keep it private. The page saves the launch session in the current tab and shortens the address. If tab storage is disabled, the full link stays visible so refresh still works. To start another tab, open the original link again. Press Ctrl+C in the terminal to end the session. The executable embeds the interface. CPU runs need only the executable and a browser. From a source checkout, use `go run ./cmd/quantaspindle gui`.

The GUI allows one interactive run at a time, with up to 500,000 scenarios, 1,000,000 steps and 128 million scenario-step updates. Multiply scenarios by steps to check the combined limit. For example, 500,000 scenarios at 252 steps use 126 million updates. The console cancels work after 60 seconds. Use the simulation CLI for longer jobs.

For a single asset, enter the scenario count, steps, unsigned seed, initial price, annual drift and annual volatility. The form expresses drift and volatility as percentages. Each step spans 1/252 of a year. Choose **Auto** to use the existing routing policy, **CPU** for a CPU run, or **CUDA** to require the GPU. For CUDA, build the trusted native runner for your NVIDIA GPU and driver, then set `QS_CUDA_RUNNER` to its path before starting the GUI. [CUDA prerequisites and build instructions](docs/cuda.md#build-and-use)

- **Configure a run.** The time horizon follows the number of steps. Use the same seed, backend, and toolchain when replaying a simulation.
- **Read the distribution.** The histogram shows terminal returns for up to 4,096 scenarios. Open **View bin counts** for the exact count in each interval. The three means below the plot use every completed scenario.
- **Compare runs.** The results identify the backend, scenario count, steps, and seed of the last successful run. Those results stay visible when you change an input, start another run, or cancel it.
- **Stop or retry.** Select **Cancel** during a run. After cancellation or an error, adjust the configuration and select **Run simulation** again.

The wireframe terrain beside the title is decorative. Its projected grid suits a simulation tool while keeping the histogram reserved for measured returns. The illustration stays still when the browser requests reduced motion.

**For GUI contributors.** Edit the HTML, CSS and JavaScript in `internal/gui/static`. From the repository root, run `go generate ./internal/gui` to rebuild the minified assets and the terrain SVG. Run `go -C internal/gui/assetgen run . -check` to check that the generated files match their sources. The generator uses a separate Go module. The application embeds its assets and uses system fonts, so opening the console requires no internet connection. [ln line-art renderer](https://github.com/fogleman/ln)

## Results and limits

- **Outputs:** final prices, simple returns, annualized sample volatility of step log returns, and maximum fractional drawdown on the sampled grid. Full paths are optional on CPU.
- **CPU:** single-asset and correlated multiasset GBM, optional discrete Markov regimes, and scenario streams unaffected by worker count or batch partition.
- **CUDA:** actual FP64 kernels for one asset with fixed drift and volatility. No supplied correlation, regimes, or stored paths. An explicit CUDA selection never falls back to CPU.
- **Performance:** measured CUDA advantages depend on workload and whether setup is included. See [historical CUDA measurements](#historical-cuda-measurements).
- **Interpretation:** presets are illustrative and uncalibrated. Scenarios follow caller assumptions; they are not forecasts. VaR/expected shortfall are finite-sample estimates, and the impact overlay is model dependent.
- **Scope:** no jumps, volatility clustering, market-data loading, dividends, financing, or transaction matching. A separate opt-in FPGA experiment processes portfolio losses after scenario generation.
- **Replay:** scoped to the same implementation, backend, and toolchain; CUDA additionally requires the same runner build and device. CPU and CUDA use different generators and are compared statistically.

## Execution and replay

`Run` schedules a bounded wave of batch jobs, waits for that wave, and calls the sink serially in scenario order. It retains no observations across waves. The sink owns delivered slices and can retain them at its own memory cost. Errors return a summary of the successfully delivered prefix. Exact tail estimates require explicit retained observations. Store complete paths only when needed.

CPU streams use versioned SplitMix64 mixing and Box-Muller normals, with separate regime streams. Run seed and scenario ID determine each stream. Worker count and batch partition do not change CPU results. Replay is scoped to the same implementation, backend, and toolchain. CPU and CUDA use different generators and floating-point functions, so their paths are compared statistically.

For many small CPU batches at arbitrary IDs, prepare a configuration once to reuse its validated correlation factor:

```go
prepared, err := (qs.CPU{}).Prepare(ctx, cfg)
if err != nil {
    return err
}
for _, first := range []uint64{80, 3, 42} { // Each ID must be below cfg.Paths.
    scenarios, err := prepared.Batch(ctx, first, 1)
    if err != nil {
        return err
    }
    // Consume or retain independently owned scenarios.
    _ = scenarios
}
```

`PreparedCPU` owns a configuration snapshot; the original configuration may be changed after `Prepare` returns. Preparation validates the same model and configured wave limits as `CPU.Batch`, and each call also checks its requested range, batch size and storage. Batch calls may run concurrently, overlap or repeat IDs. Each call uses its own context; cancellation does not invalidate the prepared object or cancel another call. Bound aggregate memory by limiting concurrent calls and retained results. No `Close` is needed. This direct-batch API is bound to its configuration; `Run` already shares its CPU factor across batches. Include preparation when measuring a complete sequence of calls.

Inputs are validated before workers start. Limits include 256 assets, four regimes, 1,000,000 steps, 1,000,000,000 scenarios, 1,024 workers, 16,384 scenarios per batch, and an estimated 512 MiB wave budget. This budget includes CPU correlation setup and estimated live scenario storage. It excludes caller retention, input storage, runtime overhead, and arbitrary allocations by custom backends. Reduce workers or batch size for large stored paths. A Backend must support concurrent batches, owned result slices, valid complete results, and cancellation.

## Optional CUDA

The Go adapter calls a separately built CUDA C++ runner. With `&cuda.Backend{}`, one child process serves all batches in a `Run`. A service handling successive requests can instead call `Prepare` once and pass its result to `hybrid.Run`. This keeps the initialized GPU available until the service closes it. Ordinary CPU builds use the Go standard library alone. [Setup and service example](docs/cuda.md#automatic-selection-and-prepared-cuda-v012)

```powershell
# Run in a Visual Studio x64 developer shell.
./scripts/build-cuda.ps1 -Nvcc 'C:/Program Files/NVIDIA GPU Computing Toolkit/CUDA/v13.2/bin/nvcc.exe'
$env:QS_CUDA_RUNNER = (Resolve-Path ./local/quantaspindle-cuda.exe).Path
go run ./cmd/quantaspindle -backend cuda -cuda-runner $env:QS_CUDA_RUNNER -workers 1 -batch 16384 -paths 65536 -summary-only
```

The Windows amd64 runner was tested with CUDA 13.2.51, Visual Studio 2022 and an RTX 3060 Laptop GPU (`sm_86`) on driver 621.24. The startup measurements used the same hardware from a Linux CUDA 12.4.131 container. NVIDIA tooling and libraries are separately licensed. [CUDA setup](docs/cuda.md) · [Validation record](docs/validation.md)

## Hedging and portfolio experiments

Run these commands from the repository root with Go 1.27.1.

```sh
go run ./cmd/qshedge -model gbm -paths 4096 -steps 252 -seed 42 -workers 4 -batch-size 128
go run ./cmd/qshedge -model heston -paths 4096 -steps 252 -seed 42 -workers 4 -batch-size 128
go run ./cmd/qsconverge -blocks 2 -paths-per-block 128
go run ./cmd/qsfpga -mode go -source portfolio -paths 4096 -seed 17
```

- `qshedge` compares discrete European call hedges across rebalance schedules and fees. Its CPU study reports GBM and Heston pricing estimates, turnover, hedge error and empirical tail loss. The results guide includes a bounded importer that verifies the declared size, record count and SHA-256 before replacing the output file. [Hedging study](docs/hedging.md) · [Measured results and published trial records](docs/hedge-results.md)
- `qsconverge` pairs Heston grids using shared Brownian increments and fixed hedge dates. `qsband develop`, `qsband freeze` and `qsband evaluate` compare frozen adaptive hedges against scheduled hedges at similar turnover on held-out paths. [Paired study and reproduction commands](docs/paired-hedging.md)
- `qsfpga` computes portfolio tail risk from streamed signed losses using a Go reference or one of two Verilator histogram simulators. The ECP5 results cover synthesis and routing of the histogram core. Physical board performance remains unmeasured. [FPGA quickstart and simulator build](docs/fpga.md) · [Measured results](docs/fpga-results.md)

## Validation and measurements

```sh
gofmt -l .
go vet ./...
go build ./...
go run ./cmd/qsbench -backend cpu
```

Public CI checks CPU scenario and hedging study replay, compares paired Heston results across worker counts and matches both RTL histogram simulations against Go. The public case-generation guide explains how to build independent Brownian paths, hedge ledgers and streams of signed portfolio losses. [Independent case generation](text-context.md) · [Local validation guidance](CONTRIBUTING.md)

### Historical CUDA measurements

Five-trial single-asset FP64 experiments on a shared RTX 3060 Laptop GPU/i9-11900H laptop found lower prepared-service latency at 4,096 and 16,384 scenarios, but CPU won when preparation and shutdown were spread across six requests. Complete cold CUDA runs had lower medians than the fastest tested CPU at larger measured sizes, including startup and shutdown. Some timing ranges overlapped, and these samples do not establish statistical significance or a general crossover. See the [v0.1.2 startup report](docs/cuda-startup.md) and its [380 timing samples](https://github.com/Roonil03/QuantaSpindle/pull/10#issuecomment-6891525836), plus the separately scoped [v0.1.1 performance report](docs/cuda-performance.md) and [raw release data](https://github.com/Roonil03/QuantaSpindle/releases/download/v0.1.1/measure.jsonl). Earlier CPU scaling, single-batch and PGO results remain separately scoped in [validation](docs/validation.md).

## Model contracts

The CPU supports single-asset and correlated multiasset geometric Brownian motion (GBM), a process whose step log returns are normal under fixed parameters. Four illustrative bull, bear, sideways, and stress presets are available through `DefaultRegimeConfig()`. You can supply your own parameters and transition matrix. These presets have no market calibration. A scenario is an outcome under the supplied assumptions, not a forecast.

Each interval uses `S_next = S * exp((mu - sigma*sigma/2)*dt + sigma*sqrt(dt)*z)`. Time is in years. Drift and volatility are annualized. Correlation describes Brownian innovations. Symmetric positive semidefinite matrices, including singular perfect correlations, are accepted within the documented numerical tolerance. No jitter is silently added. A regime governs the current interval and transitions afterward. Transition probabilities apply per step; changing `DT` also changes their time interpretation.

Each scenario reports final prices, simple returns, annualized sample volatility of step log returns, and maximum fractional drawdown on the sampled grid. One interval has zero sample volatility. Intrastep price extrema are not observed. The scenario engine excludes jumps, stochastic volatility, calibration, dividends, financing, transaction matching and market data loading. Prices stay positive in the model. Numerical overflow or underflow returns an error.

`RiskFromReturns` and `RiskFromLosses` compute exact empirical VaR and expected shortfall from observations retained by the caller. VaR uses the nearest rank `ceil(confidence*N)`. Expected shortfall averages the worst `ceil((1-confidence)*N)` losses, with at least one observation and documented near-integer rounding. Negative risk values are preserved for all-gain samples. These finite-sample estimates are not regulatory capital calculations.

For bounded-memory approximate empirical VaR and expected shortfall, [`LossHistogram`](docs/tail-risk.md) returns deterministic discretization intervals on a fixed loss grid. These intervals do not measure population uncertainty.

`SquareRootImpact` is an optional execution overlay. It reports volume, spread, signed order size, daily-volume participation, temporary and permanent impact fractions, execution price, post-trade mid, and cash cost. Its coefficients and liquidity inputs are caller supplied. All impact estimates are model dependent. The overlay does not change simulated paths automatically.

## Documentation

- [European call hedging experiment](docs/hedging.md) covers the reproducible CPU study, its cash ledger, and comparisons of trading frequency and fees.
- [European call hedging results](docs/hedge-results.md) include GBM and Heston prices, hedge losses, CPU measurements, and the commands to reproduce them.
- [Paired Heston convergence and delta-band hedging](docs/paired-hedging.md) gives the measured grid differences and compares frozen adaptive hedges with scheduled hedges at similar turnover.
- [Independent case generation](text-context.md) gives conventions and examples for Brownian paths, hedge ledgers and streaming portfolio losses.
- [Local browser GUI](#local-browser-gui) covers launch, inputs, backend selection and results.
- [Mergeable range summaries](docs/range-summary-state.md) covers replay scope, overlap checks and bounded state transport.
- [CUDA startup and automatic selection](docs/cuda-startup.md) gives small-batch comparisons with v0.1.1 and CPU, including one-off calls and repeated requests.
- [CUDA build and backend guide](docs/cuda.md): optional runner setup, supported inputs, sessions, replay, protocol, and timing definitions.
- [CUDA optimization measurements](docs/cuda-performance.md): matched workloads, repeated trials, outcomes, and measurement limits for the follow-up.
- [Benchmark reproduction](docs/benchmarks.md): commands, environment identities, trial policy, profiling, and timing boundaries.
- [Validation record](docs/validation.md): completed checks, historical baselines, and publication verification, each scoped to its source/version.
- [Design review](docs/design-review.md): mathematical choices, execution contracts, independent origin, and subsequent design amendments.
- [FPGA quickstart](docs/fpga.md) runs portfolio tail risk on Go and two simulated streaming histogram designs.
- [FPGA results](docs/fpga-results.md) compare execution times, VaR and expected-shortfall accuracy, and three ECP5 placement seeds per design.
- [Competitive comparison](docs/competitive-landscape.md): reference scope and provisional naming limits.
- [v0.1.5 release](https://github.com/Roonil03/QuantaSpindle/releases/tag/v0.1.5), [changelog](CHANGELOG.md) and [release procedure](docs/release.md) cover version-specific changes and publication checks.
- [Contribution guide](CONTRIBUTING.md), [conduct rules](CODE_OF_CONDUCT.md), and [security reporting](SECURITY.md): collaboration and private vulnerability reporting.
- [Credits](CREDITS.md), [notice](NOTICE.md), and [license](LICENSE): attribution, independent origin, and GNU GPL version 3 terms.

The project name remains provisional pending fuller registry and trademark checks. [Go Report Card](https://goreportcard.com/) has retired, so no grade or badge is claimed.

Copyright 2026 QuantaSpindle contributors. Licensed under [GNU GPL version 3](LICENSE).
