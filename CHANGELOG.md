# Changelog

## Unreleased

## v0.1.5 - 2026-12-10

QuantaSpindle v0.1.5 adds four commands for studying hedge costs, comparing Heston time grids, evaluating adaptive hedges and estimating portfolio tail risk. You can run all four on CPU. The optional FPGA workflow adds RTL simulation and reproducible ECP5 routing.

| To explore | Run from the tagged checkout |
|---|---|
| Trading frequency and fees | `go run ./cmd/qshedge -model gbm -paths 4096 -steps 252 -seed 42` |
| Paired Heston grids | `go run ./cmd/qsconverge -blocks 2 -paths-per-block 128` |
| Adaptive hedges | Start with [the three-stage band study](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.5/docs/paired-hedging.md#adaptive-stock-hedge) |
| Portfolio loss estimates | `go run ./cmd/qsfpga -mode go -source portfolio -paths 4096 -seed 17` |

### Install

Use Go 1.27.1 or later. To add the library to an existing Go module, run `go get github.com/Roonil03/QuantaSpindle@v0.1.5` there. To install the standalone CLI and open the console, run the commands below and open the full link printed in the terminal.

```sh
go install github.com/Roonil03/QuantaSpindle/cmd/quantaspindle@v0.1.5
quantaspindle gui
```

The three hedge-study commands and the FPGA experiment also run from a checkout of the [v0.1.5 source](https://github.com/Roonil03/QuantaSpindle/tree/v0.1.5). The Go build uses only the standard library. CUDA and RTL simulation have separate optional toolchains. [CUDA build guide](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.5/docs/cuda.md#build-and-use) · [FPGA setup](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.5/docs/fpga.md#quickstart)

### European call pricing and hedge losses

- `qshedge` compares 5, 21 and 63 scheduled rebalances at 0, 1 and 5 basis points of one-way trading fees. For each model it replays the same sampled prices across policies and reports the call price and sampling error, hedge RMSE, empirical VaR and expected shortfall (ES), turnover and fees. The ledger tracks financed cash, stock trades, liquidation and option settlement. It uses the same fixed-volatility Black–Scholes delta under GBM and Heston, with a separately verified analytic premium for each model. Both studies run on CPU because the ledger needs intermediate prices. [Tutorial and ledger conventions](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.5/docs/hedging.md) · [PR #77](https://github.com/Roonil03/QuantaSpindle/pull/77) · [PR #78](https://github.com/Roonil03/QuantaSpindle/pull/78)
- At 262,144 paths, 252 steps and 5 bp, moving from 5 to 63 rebalances reduced empirical 99% ES from **9.639 to 3.199** per contract under GBM and from **12.776 to 6.882** under Heston, with higher turnover in both. At 16,384 paths per seed, nominal 95% pricing intervals contained the analytic premium in 30/30 GBM trials and 29/30 Heston trials. The coverage check uses 30 seeds per model, and the Heston intervals measure sampling uncertainty at a fixed grid. The reported hedge tails are finite-sample estimates for a synthetic contract. [Study results](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.5/docs/hedge-results.md)
- On a Windows 11 Intel Core i9-11900H with Go 1.27.1 and four workers, median study time at 262,144 paths was **11.524 s for GBM** and **10.214 s for Heston**. Median full process time was 11.611 s and 10.295 s, and peak process working set was 73.5 MiB and 69.7 MiB. Each median comes from three fresh processes that replayed the same seed. Study time covers path generation, payoff aggregation and the hedge ledger. Full process time also includes startup, JSON output and exit. The analytic Heston reference was computed separately. The 87-record public manifest covers the timed matrix, pricing coverage and the independent-grid check. [Measured source](https://github.com/Roonil03/QuantaSpindle/commit/37a254f30d6f6716ef8f6717689216e314f0d1e8) · [Timing and reproduction](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.5/docs/hedge-results.md#cpu-timings-and-memory) · [Trial manifest](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.5/docs/hedge-records.json) · [PR #79](https://github.com/Roonil03/QuantaSpindle/pull/79)

### Paired Heston grids and adaptive hedging

- `qsconverge` couples the 126-, 252-, 504- and 1,008-step Heston grids by summing fine-grid Brownian increments and holding hedge dates fixed. Across 655,360 paths in 10 seed blocks, pairing reduced estimated standard errors for price differences by **95.40%–98.28%**, and for mean hedge-loss differences by **93.55%–97.55%**, relative to an equal-budget independent-grid estimate from the marginal variances. All eight paired 95% intervals include zero, so the direction of the grid effect remains unresolved. [Measured source](https://github.com/Roonil03/QuantaSpindle/commit/54289ec0e037120efc811fbff6d7c1a0928dc772) · [Convergence results and commands](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.5/docs/paired-hedging.md#heston-convergence) · [PR #81](https://github.com/Roonil03/QuantaSpindle/pull/81)
- `qsband develop`, `freeze` and `evaluate` select delta bands on separate development paths, freeze the widths and compare each band with its turnover-matched schedule on held-out paths. The largest turnover gap across six held-out comparisons was 0.45% rounded up. At 5 bp under Heston, the band matched to the 21-rebalance schedule averaged **9 trades**, with turnover **261.60 vs. 262.72** and 99% ES **6.44 vs. 8.52**. The comparison uses 65,536 held-out paths per model. These are point estimates under the specified models and prices. [Measured source](https://github.com/Roonil03/QuantaSpindle/commit/9794fe41c3fb8f4702df0a4fbb2f3ba464112c1f) · [Adaptive results and commands](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.5/docs/paired-hedging.md#adaptive-stock-hedge) · [PR #82](https://github.com/Roonil03/QuantaSpindle/pull/82)

### Streaming portfolio tail risk

- `qsfpga` is an opt-in reduction after scenario generation. It takes portfolio, synthetic or stdin losses in the range [−128, 128], accepts up to 1,048,576 observations per job, and compares a Go reference with baseline and pipelined Verilator runs. Both cores count signed Q16.16 samples in 256 bins. The host estimates empirical 95% and 99% VaR and ES, returns closed bounds for original and quantized losses, and audits the results against sorted losses. Each split job has its own risk summary. [Quickstart](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.5/docs/fpga.md) · [Host guide](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.5/docs/fpga-host.md) · [Numeric contract](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.5/docs/fpga-numeric.md) · [PR #89](https://github.com/Roonil03/QuantaSpindle/pull/89) · [PR #90](https://github.com/Roonil03/QuantaSpindle/pull/90) · [PR #91](https://github.com/Roonil03/QuantaSpindle/pull/91)
- With no stalls, the pipeline accepts **one sample per clock**, including consecutive samples in one bin. At 65,536 samples, the complete simulated core job fell from **131,841 to 66,306 clocks**, including clear and output. Across three placement seeds per ECP5-25K design at a 50 MHz constraint, median routed Fmax fell from 93.84 to 75.23 MHz while projected peak input throughput rose from 46.92 to 75.23 million samples/s. The pipeline uses 243 LUT4s and 88 registers, up from 205 and 65, and both use one embedded RAM block. These are core routing estimates with unconstrained pin placement. Physical FPGA execution, board transfers, power and hardware speedup remain unmeasured. [Measured source](https://github.com/Roonil03/QuantaSpindle/commit/f064e243910ec1ac5b305c87695307171ce10f34) · [Routed results](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.5/docs/fpga-results.md#routed-estimates) · [PR #92](https://github.com/Roonil03/QuantaSpindle/pull/92)
- All 111 matched invocations agreed on bin counts and risk results, and all sorted statistics fell within their corresponding bounds. For 1,048,576 ordinary losses on the i9-11900H under WSL2 with Go 1.27.1 and Verilator 5.020, median job times were **117.66 ms in Go**, **402.14 ms with baseline RTL simulation** and **270.71 ms with pipelined RTL simulation**. Those times span loss generation through result validation and risk reduction. Full CLI medians, including the separate sorted audit, startup and JSON output, were 1,144.88, 1,520.39 and 1,311.81 ms. The report records three fresh-process repetitions, backpressure cases, the accuracy breakdown and the scope of formal checks. [Matched measurements and verification](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.5/docs/fpga-results.md) · [PR #93](https://github.com/Roonil03/QuantaSpindle/pull/93)

### Local console, data handling and verification

- The local browser console uses a private launch link. Open the complete URL printed in the terminal, including its fragment. The console supports one active run, up to 500,000 scenarios, up to 1,000,000 steps, up to 128 million scenario-step updates and a 60-second deadline. The simulation CLI remains available for longer jobs. [Console tutorial](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.5/README.md#local-browser-gui)
- The public hedge-result importer validates bounded inputs and checks the declared record count, byte count and SHA-256 before replacing its output. Binary range summary reads validate supported dimensions and handle large valid range collections more efficiently. [Hedge trial reproduction](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.5/docs/hedge-results.md#reproduce-the-study) · [Mergeable range summaries](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.5/docs/range-summary-state.md)
- Public CI builds the commands, verifies embedded assets, exercises CPU scenario and hedge replay, and compares both Verilator designs with Go under stalls. Test-only sources, fixtures and raw study outputs live in ignored local paths. The public guide gives conventions for building independent Brownian path, ledger and loss-histogram cases. [Independent verification guide](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.5/text-context.md) · [PR #80](https://github.com/Roonil03/QuantaSpindle/pull/80)
- The reviewed implementation passed public CI, Linux Go race checks and the Windows Go suite with the native runner on an RTX 3060 Laptop GPU. Chrome checks exercised CPU, Auto and CUDA, refresh, cancellation, restart and disabled tab storage. The importer passed 15 checks and reproduced the 87 published records. Both Verilator variants matched Go on a 4,096-path portfolio job with backpressure. [Reviewed implementation](https://github.com/Roonil03/QuantaSpindle/commit/5c9e37448129a38cd9700e84ff3b5a560a0db59f) · [Checks](https://github.com/Roonil03/QuantaSpindle/actions/runs/48560362610) · [Validation record](https://github.com/Roonil03/QuantaSpindle/blob/v0.1.5/docs/validation.md)

[Full comparison from v0.1.4](https://github.com/Roonil03/QuantaSpindle/compare/v0.1.4...v0.1.5)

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
