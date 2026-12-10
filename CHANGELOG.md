# Changelog

## Unreleased

- Add `qsfpga` for opt-in portfolio tail risk with a Go reference and two Verilator simulations. The pipeline accepts consecutive updates to one bin at one sample per cycle without stalls. The ECP5 estimates cover the routed histogram core. Physical board performance remains unmeasured. [Quickstart](docs/fpga.md) · [Results](docs/fpga-results.md)

- Add `qsconverge` for paired Heston grid comparisons and `qsband` for development, freezing and held-out evaluation of adaptive delta hedges. [Measured results and commands](docs/paired-hedging.md)
- Keep test-only sources, fixtures and raw study outputs in ignored local paths. Public CI builds and exercises the commands. [Independent case-generation guide](text-context.md)

- Add `qshedge`, a CPU experiment for a discretely hedged European call with Black–Scholes and Heston premium comparisons and empirical trading-cost and tail-loss results. [Experiment guide](docs/hedging.md) · [Benchmark results](docs/hedge-results.md) · [Independent ledger checks](text-context.md)

## v0.1.4 - 2026-12-06

### Local browser GUI

Install the CLI and start a local simulation in your browser.

```sh
go install github.com/Roonil03/QuantaSpindle/cmd/quantaspindle@v0.1.4
quantaspindle gui
```

- Open the loopback URL printed in the terminal. The executable embeds the interface, and CPU runs work offline. CUDA uses the optional native runner configured through `QS_CUDA_RUNNER`.
- Set the scenario count, steps, seed, initial price, drift and volatility for a single asset. Choose Auto, CPU or CUDA, and cancel an active run from the form.
- Inspect the terminal-return histogram or its keyboard-accessible bin table. The histogram samples up to 4,096 scenarios. Mean terminal return, realized volatility and maximum drawdown use the full run.
- The console keeps the last completed results, backend and run settings visible while you edit inputs, run again, or recover from a cancellation or error. The responsive layout supports narrow screens and reduced motion.

[GUI guide and running screenshot](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.4/README.md#local-browser-gui) · [Release validation](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.4/docs/validation.md)

## v0.1.3 - 2026-11-30

### Simulation and replay

- Run explicit scenario ID ranges on CPU or CUDA with `RunRange` and the CLI flags `-start-id` and `-count`. The range retains its original IDs and seed mapping. Use `-select-only` to preview automatic backend selection for a full run. [CUDA ranges and selection](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.3/docs/cuda.md#scenario-ranges-and-selection-preview)
- Reuse a validated CPU correlation factor across concurrent batches with `CPU.Prepare` and `PreparedCPU.Batch`. The prepared CPU backend owns a snapshot of its configuration.
- Aggregate delivered scenarios across disjoint ranges with `RunRangeWithState` and binary-serializable `RunSummaryState`. Merges check provenance and reject overlapping ranges. A returned state can represent a successfully delivered prefix after a failed run. [Mergeable range summaries](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.3/docs/range-summary-state.md)

### Risk and numerical fixes

- Estimate empirical VaR and expected shortfall from streamed losses using `LossHistogram`. Callers supply the bounds and bin count, and the API returns intervals for both estimates. [Streamed tail-risk intervals](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.3/docs/tail-risk.md)
- Preserve sample deviation for tiny and subnormal losses. Risk means, expected shortfall, and run summary means retain finite results and cancellation residuals in cases where intermediate arithmetic previously overflowed or rounded them away.
- Preserve representable prices and volatility at floating-point boundaries, including tiny CPU log returns and CUDA steps whose direct exponential underflows. Prepared CUDA direct batches validate the requested count. Portfolio loss and square-root impact calculations retain representable results across overflowing intermediate terms and near rounding boundaries.

### CLI and benchmarks

- Add `-validate-only`, `-progress-every`, and opt-in `-json-errors` for startup failures. Errors after run metadata include elapsed time and available routing or CUDA statistics. [CLI error records](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.3/docs/cli-errors.md)
- Deduplicate effective `qsbench` cases before warm-up, record Go build and CUDA runner identities, and strengthen startup benchmark case and timing validation. Benchmark build scripts accept an explicit CUDA architecture. Published v0.1.2 timings describe their recorded source and hardware. [Benchmark guide](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.3/docs/benchmarks.md)

## v0.1.2 - 2026-11-15

### Automatic selection and prepared CUDA

- The CLI now defaults to `-backend auto`. The new `hybrid` Go package selects one backend before delivering output and reports its decision. CPU handles multiple assets, regimes, correlations and stored paths. Pin `-backend cpu` or `-backend cuda` for replay: the backends use different random generators.
- `cuda.Backend.Prepare` initializes a reusable device process for successive requests. Applications own its lifetime and can pass it to `hybrid.Run` or `quantaspindle.Run`. The ordinary CUDA backend continues to close its process at the end of each run.
- Automatic selection considers cold CUDA from 262,144 scenarios and prepared CUDA from 4,096, with at least 252 steps and a supported single-asset model. These are measured-workload heuristics, not a general crossover guarantee. Missing runners and classified device initialization failures can select CPU before output. Cancellation, protocol and numerical errors still propagate; a later failure never mixes CPU and CUDA output in one run.

### Measured latency and scope

- Five trials on an NVIDIA RTX 3060 Laptop GPU (6,144 MiB) and Intel Core i9-11900H (8 cores/16 logical CPUs), using Go 1.27.1 and CUDA 12.4.131 in a Linux container, compared one-asset FP64 workloads with 252 steps, seed 1 and no stored paths. Complete request clocks include routing, execution and owned-process cleanup; CLI startup and JSON encoding are excluded. Ready calls use an already prepared process. The six-request figures include preparation, all requests and shutdown, divided by six.
- At 4,096 and 16,384 scenarios, ready automatic CUDA medians were **2.671 ms and 10.444 ms**, versus the fastest tested CPU medians of **6.536 ms and 26.751 ms** (2.45x and 2.56x ratios). Cold automatic calls selected CPU and took 6.210 ms and 29.236 ms. Including setup and shutdown over six requests raised automatic per-request medians to **25.614 ms and 34.662 ms**, both slower than CPU. At 256 scenarios both policies selected CPU.
- At 524,288 scenarios, cold automatic CUDA took **417.568 ms** versus **810.008 ms** on the fastest tested CPU; ready automatic CUDA took 282.183 ms, and six requests including setup averaged 311.097 ms per request. Fresh forced CUDA and tagged v0.1.1 had overlapping trial ranges at every measured size. The measurements do not establish a cold CUDA improvement over v0.1.1, statistical significance, or performance on other hardware.
- The [startup report](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.2/docs/cuda-startup.md) records all trial ranges, timing boundaries, configurations, hardware and reproduction commands. Measurements used [source `2db2704`](https://github.com/Roonil03/QuantaSpindle/commit/2db27040b08b6094766196bf0d93b99e2114093b), compared with the unchanged [v0.1.1 source](https://github.com/Roonil03/QuantaSpindle/tree/v0.1.1). [All 380 public latency samples](https://github.com/Roonil03/QuantaSpindle/pull/10#issuecomment-6891525836) retain those source identities. Earlier v0.1.1 and v0.1.0 measurements below remain scoped to their original experiments.

### Validation

- The measured implementation passed rebuilt real-device tests before timing and `go test -race -count=1 ./...` afterward. The record checker verified 340 current, 20 tagged and 20 alternate-runner records, including routing and replay. Tested CUDA summaries matched v0.1.1 exactly; CPU-routed summaries matched explicit CPU. See the [source-specific validation record](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.2/docs/cuda-startup.md#hardware-validation-and-source) and [release checks](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.2/docs/validation.md) for their respective scope and outcomes.

## v0.1.1 - 2026-11-15

### Changed

- Added optional per-run backend sessions. `Run` owns session startup and closure; existing batch-only backends retain their interface.
- CUDA serves batches through one native `--stream` process per run and reuses device resources. Direct `Backend.Batch` keeps the v1 one-shot interface. The CLI needs no new flags.
- Preserved the FP64 model and Philox seed/scenario-ID mapping; unsupported CUDA models still fail explicitly. Rebuild the native runner with the Go adapter for stream capability.
- Reorganized the README around usage, outputs, limits, and a point-wise documentation index. Historical baselines and optimized measurements are separately scoped.

### Measurements and validation

- Passed [implementation CI](https://github.com/Roonil03/QuantaSpindle/actions/runs/43689434736) on `b5f1a31` and the rebuilt real-GPU suite in the recorded CUDA 12.4.131 container. Streaming output exactly matched one-shot replay across partitions and overlapping independent runs; portable subprocess tests covered cancellation, protocol failures, and cleanup.
- On the recorded Linux RTX 3060 Laptop/i9-11900H setup, full-run CUDA medians at 262,144 and 524,288 scenarios were 381.30 ms and 505.46 ms, versus the fastest measured CPU configurations at 509.16 ms and 980.90 ms (1.34x and 1.94x). At 524,288 scenarios, the released one-shot runner measured 5,997.17 ms (11.86x the v0.1.1 latency). These are sample-median ratios; the 262,144-scenario CPU/CUDA trial ranges overlapped. CPU won all three smaller cases; these shared-host results do not establish statistical significance or a general crossover.
- The five-trial experiment, exact settings, source identities, timing boundaries, min/max and limits are recorded in [CUDA performance](docs/cuda-performance.md), with raw `measure.jsonl` trials in the [v0.1.1 release assets](https://github.com/Roonil03/QuantaSpindle/releases/tag/v0.1.1). Historical v0.1.0 figures below remain measurements of the original source.
- The original v0.1.0 tag is unchanged. Optimization behavior and follow-up measurements belong to v0.1.1; editing the original GitHub release notes does not alter that tag.

### Documentation and publication verification

- Updated installation instructions for the public repository and verified an unauthenticated v0.1.0 download through the public Go proxy on 2026-11-15.
- Verified the versioned pkg.go.dev API documentation and added its working reference badge.
- Enabled and verified GitHub private vulnerability reporting, and documented its private reporting URL.
- Recorded that Go Report Card has retired; no grade or badge is claimed.

## v0.1.0 - 2026-11-15

### Added

- An independent design review and source comparison for the Go and CUDA scenario engine.
- Contribution, conduct, security, attribution, and release documentation under GNU GPL version 3.
- A Go API for multiasset GBM, configurable regimes, validated semidefinite correlations, deterministic scenario streams, bounded ordered streaming, and cancellation.
- Risk summaries, a separate square-root execution-impact estimate, a streaming JSON CLI, and a Go usage example.
- Optional real FP64 CUDA kernels, a bounded binary process adapter, device metadata and timing, build guides, and conditional hardware tests.
- Synthetic correctness tests, repeated CPU benchmarks, profiling commands, a standard Go PGO comparison, and CI configuration.
- An FPGA extension guide and configuration template. No FPGA execution is implemented.

### Validation

- Passed CPU unit and race checks in the pinned Go 1.27.1 Linux container.
- Passed rebuilt native RTX 3060 CUDA correctness tests, including replay, analytical and CPU moment checks, malformed requests, output limits, and process cancellation.
- Recorded five-trial CPU scaling measurements and a separate standard Go PGO experiment with explicit limits in docs/validation.md.
- Passed real GPU tests in a separately identified CUDA 12.4 Linux container and recorded matched five-trial CPU/CUDA batch measurements. The tested runner did not beat CPU median full execution time at those batch sizes.
- Passed GitHub Actions CPU checks on delivery commit `19779c1` (run 43687073691), and authenticated private consumer download at that commit.

### CUDA optimization follow-up in v0.1.1

- CUDA process/device reuse and its new measured results require [v0.1.1](https://github.com/Roonil03/QuantaSpindle/releases/tag/v0.1.1); see the [performance report](docs/cuda-performance.md). In the follow-up shared-host experiment, 524,288 scenarios took 505.46 ms with v0.1.1 CUDA versus 5,997.17 ms with the matched released one-shot runner and 980.90 ms with the fastest measured CPU configuration. CPU won the three smaller cases. These optimized results require v0.1.1 and are not behavior or performance of the v0.1.0 source. The original tag and historical results are unchanged.

### Known limitations

- At the initial release checkpoint, public fetching and pkg.go.dev indexing awaited visibility/publication verification. The v0.1.1 follow-up above records the later successful v0.1.0 checks.
- At that checkpoint, no private vulnerability reporting route had been verified. It was enabled and verified in the later follow-up above.
- CUDA supports one asset with constant GBM parameters, without regimes, correlation or stored paths.
- Market calibration is not provided.
- No FPGA board, vendor emulation, or bitstream has been validated.
