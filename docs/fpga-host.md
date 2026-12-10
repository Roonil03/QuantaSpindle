# Running the FPGA loss histogram

`qsfpga` generates or reads portfolio losses, quantizes each accepted loss to signed Q16.16, and counts them in 256 bins. The normal QuantaSpindle CPU and CUDA commands run independently. The RTL path uses a local Verilator process. Its timings are simulation measurements. Physical board execution is unsupported and a request for it fails explicitly.

From the repository root, use Go 1.27.1 for the matched Go run. To use RTL simulation, build the simulator with the FPGA quickstart and pass the resulting executable for your operating system. If you build the simulator in WSL, run the Go command or a Linux build of it inside WSL too.

```sh
go run ./cmd/qsfpga -mode go -source portfolio -paths 4096 -seed 17
go run ./cmd/qsfpga -mode rtl-sim -runner ./accelerators/fpga/build/baseline/qs-histogram \
  -source portfolio -paths 4096 -seed 17
```

Each completed job writes one JSON record to stdout. An invalid flag, rejected job, timeout, interrupted transport, or audit mismatch exits with an error on stderr. A job that fails yields no record. Records from earlier completed jobs stay valid.

## Loss sources

- `portfolio` runs the existing Go CPU scenario engine over absolute scenario IDs and computes each loss with `PortfolioLoss`. The example holds 0.50 shares of an asset initially priced at 90 and 0.75 shares of an asset initially priced at 65. It uses 12 steps of 1/48 year and 0.35 return correlation. Annual drift is 0.035 and 0.02, and annual volatility is 0.18 and 0.25, respectively.
- `stdin` takes one floating-point cash loss per line, with blank lines allowed. The supported finite range is [−128, 128], inclusive. Gains are negative losses. `-paths` sets the job size and EOF closes a shorter final job. Empty input is an error.
- `ordinary` uses a centered sum of 12 uniform draws scaled to a standard deviation of six cash units. `heavy` replaces 8% of the ordinary draws with an equiprobable sign and a Pareto magnitude with shape two truncated to [16, 128]. `boundary` samples exact bin edges and offsets up to three quarters of a Q16.16 quantum. `spread` samples uniformly across the supported range. `hot` samples in a single bin.

```sh
printf '%s\n' -3.5 0 2.25 15 128 | go run ./cmd/qsfpga -source stdin -paths 5
```

Generated inputs use `-paths` for the total sample count and `-seed` for replay. A generated run larger than 1,048,576 samples requires an explicit `-job-size` of at most 1,048,576. The generator continues across batch boundaries. Each record describes its own job with a 1-based `job` number and a 0-based `offset` into the full input. Risk estimates apply to that job's losses. Cash values outside the contract cause an error before submission.

The source version, Go version, and seed appear in every record. The seed is null for stdin. To match data across runs, compare `loss_sha256` over the original little-endian binary64 values and `word_sha256` over the little-endian Q16.16 words, in the order supplied. The synthetic distributions use a local, seeded Go PCG generator with a fixed second seed word.

## Simulator host protocol v1

The Go package exposes `fpga.RunSimulator` for prepared jobs. It launches the selected executable with no arguments. The transport uses stdin and stdout, with diagnostics on stderr. Host validation covers the request range and count, exact reply framing, capabilities, echoed job information, plausible cycle and elapsed timings, and sample conservation. The CLI additionally compares each bin against `fpga.Count` and performs the sorted audit.

All integer fields below use little-endian byte order. The request consists of four uint32 words followed by exactly *N* signed int32 Q16.16 words and EOF.

1. Magic bytes `QSH1` (uint32 `0x31485351`).
2. Version `1`.
3. Sample count *N* in [1, 1,048,576].
4. Backpressure period `0` or an integer from 2 to 1,000,000.

The reply begins with nine uint32 words in this order.

1. Magic bytes `QSR1` (uint32 `0x31525351`).
2. Version `1`.
3. Variant `1` for baseline or `2` for pipeline.
4. Status `0` for success, `1` for invalid count, `2` for an out-of-range loss, `3` for an RTL input last marker out of position, `4` for cancellation, `5` for a malformed wire-level request, or `6` for simulator failure.
5. Bin count `256`.
6. Maximum sample count `1048576`.
7. Fixed-point scale `65536`.
8. Accepted sample count, either *N* on success or zero on failure.
9. Echoed backpressure period.

A success header is followed by five uint64 fields giving total, input, and output RTL cycles, then simulator read and compute wall nanoseconds. Next come 256 uint32 counts in ascending bin order and one uint64 field giving simulator write wall nanoseconds. EOF follows the last field. A nonzero status ends the reply at the header. A nonzero subprocess exit is a transport failure even if the process produced stdout.

`-timeout` sets the deadline for each job, including reading losses and the offline audit. The default is 30 seconds. RunSimulator respects its caller's Go context. Canceling a running command terminates the simulator subprocess, discards the affected job, and releases its pipes. The simulation starts from reset on the next invocation.

## Matched timing and accuracy

Choose the same source, sample count and seed for Go and RTL. Use sizes 4,096, 65,536, and 1,048,576 with `ordinary`, `heavy`, and `boundary` for the accuracy matrix. Use `spread` and `hot` to compare throughput across bin collision rates. Set `-stall K` to withhold new input offers and output readiness on every *K*th simulated job cycle. An input already valid remains stable until accepted.

All `timing_ns` fields are elapsed wall nanoseconds.

- `generation` includes model execution or reading stdin. `preparation` includes range checks, quantization, input hashing, and request encoding when using RTL.
- `transfer` is the child process's request-read time plus its reply-write time, ending at the count flush just before the final timing word. Go has zero transfer time.
- `processing` is the child process's Verilator execution including model setup, reset, clear, accumulation and output, or the wall time of the matched Go `fpga.Count` call.
- `finish` includes reply validation in RTL mode and the two host risk reductions. `total` measures the whole job from source acquisition through finish.
- `process_elapsed` measures the RTL subprocess call. `process_overhead` subtracts child read, compute, and write time from that measurement. This remainder includes process startup, cleanup, and uncaptured transport overhead. Both fields are already represented in `total`.
- `audit` is measured separately after `total` stops. It includes the additional Go count comparison in RTL mode and the independent sorted accuracy checks. JSON serialization is outside the recorded stages.

The `simulated_cycles` fields apply to RTL runs. Total spans the start handshake through the last output handshake, inclusive. Input spans first input-ready through last input acceptance. Output spans first output-valid through last output acceptance. The input and output fields include stalls within their respective phases. Report them in cycles. The elapsed wall times include host and simulator execution and are sensitive to the host machine and OS clock resolution.

Both modes return counts and two `risk` entries at 95% and 99%. VaR and expected shortfall each have a midpoint estimate and closed bounds for quantized losses. The original-loss bounds expand for Q16.16 rounding. The sorted audit computes signed quantization error, binning error, and implementation error separately. A count or word mismatch, a failed bound check, or a midpoint implementation error over `1e-12` cash units fails the job.

See the [FPGA quickstart](fpga.md) for simulator build instructions and [text context](../text-context.md) for public numeric examples.
