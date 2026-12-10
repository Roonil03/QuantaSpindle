# Contributing

For FPGA changes, start with the [CPU and RTL quickstart](docs/fpga.md), generate independent signed losses using the [public numeric and timing conventions](text-context.md#streaming-portfolio-losses), and reproduce the [matched comparison](docs/fpga-results.md). Compare every bin and both risk levels, including under backpressure. Keep waveforms, formal harnesses and raw trial records in ignored paths. The separate FPGA CI job creates its portfolio inputs at run time.

Use Go 1.27.1 or a later supported Go release. The CPU package needs only the Go standard library. From the repository root, check formatting, vet and build the packages, and verify the embedded console assets. Run `gofmt -w` on any Go files listed by the formatting check.

```sh
gofmt -l .
go vet ./...
go build ./...
go -C internal/gui/assetgen run . -check
```

When your working tree includes local Go tests and benchmarks, run them separately.

```sh
go test ./...
go test -race ./...
go test -run '^$' -bench . -benchmem -count 5 ./...
```

The race check needs cgo and a supported C compiler and covers Go concurrency. Public CI builds the commands, checks CPU replay across worker counts, batch sizes and a scenario range, and runs a small CPU benchmark. It also checks GBM and Heston hedging replay and compares paired Heston results across worker counts. CUDA validation requires the optional NVIDIA toolkit, driver, compiler, and hardware. [CI workflow](.github/workflows/checks.yml) · [CUDA setup](docs/cuda.md)

Open a pull request against main. Describe the input that changes behavior and the result after the change. Include the commands you ran and their results. For a failed check, include the command, tool versions, and a small synthetic example. Never attach credentials or private data.

For [local console](README.md#local-browser-gui) changes, open the complete launch link and check a small CPU run before and after refreshing the same tab. Check that cancellation allows a new run. Keep the terminal link and request credentials out of screenshots, logs and reports.

For model changes, state the formula, units, assumptions, and analytical or statistical checks. Set statistical tolerances before measuring the result. For performance changes, include the same workload before and after, repeated trials, machine and toolchain details, and full execution time including transfers. Report correctness and speed separately. Keep the immutable v0.1.0 baselines labeled with their source and record follow-up optimization experiments separately. CUDA lifecycle changes must exercise cancellation, failure cleanup, malformed/truncated streams, stale runner rejection, and repeated multibatch execution, in addition to analytical device checks. See [performance reproduction](docs/cuda-performance.md) for the follow-up workload.

Keep test-only source, fixtures, private expected outputs, raw experiment data, local container files, profiles, credentials, and vendor build output in ignored local paths. Keep public examples, model and metric conventions, runnable experiment harnesses, and reproducibility instructions in Git. Inspect `git status --short` before committing. [Independent Brownian and ledger checks](text-context.md)

For changes to automatic dispatch, exercise an unsupported GPU model, a missing device, and the case where a run fails after delivering results. Compare cold and prepared execution separately and report the selected backend for each workload. See the [startup experiment](docs/cuda-startup.md).

Contributions must be compatible with GNU GPL version 3. Record any new dependency, dataset, or material technical source in CREDITS.md. Check its license before adding it. Do not copy the conceptual reference implementation.
